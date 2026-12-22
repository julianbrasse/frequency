package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"math/bits"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/julianbrasse/frequency/internal/auth"
	"github.com/julianbrasse/frequency/internal/media"
	"github.com/julianbrasse/frequency/internal/model"
	"github.com/julianbrasse/frequency/internal/store"
)

func solveTestPoW(t *testing.T, ch auth.PoWChallenge) string {
	t.Helper()
	for n := 0; n < 200000; n++ {
		nonce := strconv.Itoa(n)
		sum := sha256.Sum256([]byte(ch.Salt + ":" + nonce))
		zeros := 0
		for _, b := range sum {
			if b == 0 {
				zeros += 8
				continue
			}
			zeros += bits.LeadingZeros8(b)
			break
		}
		if zeros >= ch.Difficulty {
			return nonce
		}
	}
	t.Fatalf("failed to solve test PoW")
	return ""
}

func makeTestPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 7), G: uint8(y * 7), B: 120, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestMilestone2SecurityAndCommunityFlow(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	secret := []byte("test-secret-key-32-bytes-minimum!!")
	authSvc, err := auth.NewService(st, "localhost", []string{"http://localhost:8080"}, secret)
	if err != nil {
		t.Fatalf("auth service: %v", err)
	}
	antiBot := auth.NewAntiBot(secret, 8) // fast 8-bit difficulty for unit tests
	mediaProc, err := media.NewProcessor(t.TempDir())
	if err != nil {
		t.Fatalf("media proc: %v", err)
	}

	srv := NewServer(st, NewSSEHub(), nil).WithCommunity(authSvc, antiBot, mediaProc, t.TempDir())
	h := srv.Handler()

	// 1. Seed an official event and verify Tune Out NEVER downgrades OFFICIAL_TELEMETRY.
	now := time.Now().UTC()
	_ = st.InsertEvent(context.Background(), model.FrequencyEvent{
		ID:         "urn:freq:official:1",
		FeedID:     "ch-alertswiss",
		PostType:   model.PostTypeOfficialBulletin,
		Topology:   model.TopologyGeoPoint,
		Domain:     model.DomainHazard,
		Severity:   4,
		Title:      "Official Alert",
		SourceTier: model.SourceTierOfficialTelemetry,
		AuthorTier: model.AuthorTierSystem,
		OccurredAt: now,
		UpdatedAt:  now,
	})

	for i := 0; i < 3; i++ {
		updated, err := st.RecordSignal(context.Background(), "urn:freq:official:1", "usr:bot"+strconv.Itoa(i), model.AuthorTierPseudonymous, "flag")
		if err != nil {
			t.Fatalf("RecordSignal official: %v", err)
		}
		if updated.SourceTier != model.SourceTierOfficialTelemetry {
			t.Fatalf("Hard Separation violated: official event downgraded to %s", updated.SourceTier)
		}
	}

	// 2. Anonymous report with PNG attachment + PoW anti-bot.
	var ch auth.PoWChallenge
	pngBytes := makeTestPNG(t)

	postReport := func(postType, salt, n, remoteIP string) *httptest.ResponseRecorder {
		var body bytes.Buffer
		w := multipart.NewWriter(&body)
		_ = w.WriteField("title", "Smoke rising near Stadelhofen rail bridge")
		_ = w.WriteField("summary", "Visible plume from north platform.")
		_ = w.WriteField("post_type", postType)
		_ = w.WriteField("domain", "TRANSIT")
		_ = w.WriteField("lat", "47.3667")
		_ = w.WriteField("lon", "8.5486")
		_ = w.WriteField("strip_metadata", "true")
		_ = w.WriteField("pow_salt", salt)
		_ = w.WriteField("pow_nonce", n)
		_ = w.WriteField("pow_signature", ch.Signature)
		_ = w.WriteField("pow_expires_at", strconv.FormatInt(ch.ExpiresAt, 10))
		part, _ := w.CreateFormFile("file", "photo.png")
		_, _ = part.Write(pngBytes)
		_ = w.Close()

		req := httptest.NewRequest(http.MethodPost, "/api/reports", &body)
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.RemoteAddr = remoteIP + ":1234"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// Anonymous cannot publish PRESS_RELEASE (403).
	chPress := antiBot.IssueChallenge()
	ch = chPress
	recPress := postReport("PRESS_RELEASE", chPress.Salt, solveTestPoW(t, chPress), "198.51.100.10")
	if recPress.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for anonymous PRESS_RELEASE, got %d", recPress.Code)
	}

	// Valid anonymous LIVE_INCIDENT succeeds (201) and lands in Static (UNVERIFIED_REPORT), not Stream.
	ch1 := antiBot.IssueChallenge()
	ch = ch1
	nonce1 := solveTestPoW(t, ch1)
	rec1 := postReport("LIVE_INCIDENT", ch1.Salt, nonce1, "198.51.100.10")
	if rec1.Code != http.StatusCreated {
		t.Fatalf("expected 201 for valid report, got %d: %s", rec1.Code, rec1.Body.String())
	}
	var created model.FrequencyEvent
	_ = json.Unmarshal(rec1.Body.Bytes(), &created)
	if created.SourceTier != model.SourceTierUnverifiedReport {
		t.Fatalf("expected UNVERIFIED_REPORT, got %s", created.SourceTier)
	}
	if len(created.Media) != 1 || !created.Media[0].MetadataStrip || created.Media[0].DHash == "" {
		t.Fatalf("expected stripped PNG with dHash, got %+v", created.Media)
	}

	// Replaying the exact same PoW challenge must fail (403).
	recReplay := postReport("LIVE_INCIDENT", ch1.Salt, nonce1, "198.51.100.10")
	if recReplay.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on PoW replay, got %d", recReplay.Code)
	}

	// 4th anonymous POST from the same IP hits rate limit (429).
	chRL := antiBot.IssueChallenge()
	ch = chRL
	recRL := postReport("LIVE_INCIDENT", chRL.Salt, solveTestPoW(t, chRL), "198.51.100.10")
	if recRL.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on 4th anonymous attempt, got %d", recRL.Code)
	}

	// Uploading the exact same PNG from another IP flags duplicate_of_id.
	ch2 := antiBot.IssueChallenge()
	ch = ch2
	recDup := postReport("LIVE_INCIDENT", ch2.Salt, solveTestPoW(t, ch2), "198.51.100.11")
	if recDup.Code != http.StatusCreated {
		t.Fatalf("expected 201 for duplicate media test, got %d: %s", recDup.Code, recDup.Body.String())
	}
	var dupEv model.FrequencyEvent
	_ = json.Unmarshal(recDup.Body.Bytes(), &dupEv)
	if dupEv.Media[0].DuplicateOfID != created.ID {
		t.Fatalf("expected duplicate_of_id=%s, got %q", created.ID, dupEv.Media[0].DuplicateOfID)
	}

	// Sybil guard: two brand-new Passkeys (< 7 days old) must NOT promote UNVERIFIED_REPORT to CORROBORATED.
	_ = st.CreateUser(context.Background(), model.User{ID: "new1", Handle: "new_1", AuthorTier: model.AuthorTierPseudonymous, CreatedAt: now})
	_ = st.CreateUser(context.Background(), model.User{ID: "new2", Handle: "new_2", AuthorTier: model.AuthorTierPseudonymous, CreatedAt: now})
	_, _ = st.RecordSignal(context.Background(), created.ID, "usr:new1", model.AuthorTierPseudonymous, "confirm")
	notPromoted, _ := st.RecordSignal(context.Background(), created.ID, "usr:new2", model.AuthorTierPseudonymous, "confirm")
	if notPromoted.SourceTier != model.SourceTierUnverifiedReport {
		t.Fatalf("Sybil guard failed: brand-new Passkeys promoted event to %s", notPromoted.SourceTier)
	}

	// Two aged Passkeys (>= 7 days old) DO promote UNVERIFIED_REPORT -> CORROBORATED.
	tenDaysAgo := now.Add(-10 * 24 * time.Hour)
	_ = st.CreateUser(context.Background(), model.User{ID: "vet1", Handle: "vet_1", AuthorTier: model.AuthorTierPseudonymous, CreatedAt: tenDaysAgo})
	_ = st.CreateUser(context.Background(), model.User{ID: "vet2", Handle: "vet_2", AuthorTier: model.AuthorTierPseudonymous, CreatedAt: tenDaysAgo})
	_, _ = st.RecordSignal(context.Background(), created.ID, "usr:vet1", model.AuthorTierPseudonymous, "confirm")
	promoted, _ := st.RecordSignal(context.Background(), created.ID, "usr:vet2", model.AuthorTierPseudonymous, "confirm")
	if promoted.SourceTier != model.SourceTierCorroborated {
		t.Fatalf("expected promotion to CORROBORATED after 2 aged Passkey Tune-Ins, got %s", promoted.SourceTier)
	}

	// Operator SetUserTier + DeleteEvent takedown work cleanly.
	if err := st.SetUserTier(context.Background(), "vet_1", model.AuthorTierVerified, "SBB Media Office"); err != nil {
		t.Fatalf("SetUserTier: %v", err)
	}
	if _, err := st.DeleteEvent(context.Background(), dupEv.ID); err != nil {
		t.Fatalf("DeleteEvent: %v", err)
	}
	if gone, _ := st.GetEvent(context.Background(), dupEv.ID); gone != nil {
		t.Fatalf("expected deleted event to be nil")
	}
}
