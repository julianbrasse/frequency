package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/julianbrasse/frequency/internal/model"
	"github.com/julianbrasse/frequency/internal/store"
)

func TestAPIEndpoints(t *testing.T) {
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	now := time.Now().UTC()
	_ = st.SaveFeedHealth(context.Background(), model.FeedHealth{
		FeedID:     "ch-alertswiss",
		Name:       "Alertswiss",
		Status:     "ok",
		EventCount: 1,
	})
	_ = st.ReplaceFeedEvents(context.Background(), "ch-alertswiss", []model.FrequencyEvent{
		{
			ID:         "urn:freq:test:1",
			FeedID:     "ch-alertswiss",
			PostType:   model.PostTypeOfficialBulletin,
			Topology:   model.TopologyGeoPoint,
			Domain:     model.DomainHazard,
			Severity:   3,
			Title:      "Test Bulletin",
			OccurredAt: now,
			UpdatedAt:  now,
		},
	})

	srv := NewServer(st, NewSSEHub(), nil)
	h := srv.Handler()

	// Test /api/health
	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/health, got %d", rec.Code)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing security header X-Content-Type-Options")
	}

	// Test /api/events
	req2 := httptest.NewRequest(http.MethodGet, "/api/events?domain=HAZARD", nil)
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 on /api/events, got %d", rec2.Code)
	}
	var payload struct {
		Count  int                    `json:"count"`
		Events []model.FrequencyEvent `json:"events"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode events: %v", err)
	}
	if payload.Count != 1 || payload.Events[0].ID != "urn:freq:test:1" {
		t.Fatalf("unexpected events payload: %+v", payload)
	}
}
