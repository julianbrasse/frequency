package api

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/julianbrasse/frequency/internal/auth"
	"github.com/julianbrasse/frequency/internal/feeds"
	"github.com/julianbrasse/frequency/internal/model"
)

func (s *Server) handleChallenge(w http.ResponseWriter, r *http.Request) {
	if s.antiBot == nil {
		writeError(w, http.StatusServiceUnavailable, "anti-bot unavailable")
		return
	}
	writeJSON(w, http.StatusOK, s.antiBot.IssueChallenge())
}

func (s *Server) handleAuthMe(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeJSON(w, http.StatusOK, map[string]any{"authenticated": false})
		return
	}
	u := s.auth.CurrentUser(r)
	if u == nil {
		writeJSON(w, http.StatusOK, map[string]any{"authenticated": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": true, "user": u})
}

func (s *Server) handleRegisterBegin(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeError(w, http.StatusServiceUnavailable, "passkeys unavailable")
		return
	}
	var body struct {
		Handle string `json:"handle"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	token, opts, err := s.auth.BeginRegister(r.Context(), body.Handle)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "options": opts})
}

func (s *Server) handleRegisterFinish(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeError(w, http.StatusServiceUnavailable, "passkeys unavailable")
		return
	}
	token := r.URL.Query().Get("token")
	u, err := s.auth.FinishRegister(w, r, token)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": true, "user": u})
}

func (s *Server) handleLoginBegin(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeError(w, http.StatusServiceUnavailable, "passkeys unavailable")
		return
	}
	var body struct {
		Handle string `json:"handle"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	token, opts, err := s.auth.BeginLogin(r.Context(), body.Handle)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "options": opts})
}

func (s *Server) handleLoginFinish(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeError(w, http.StatusServiceUnavailable, "passkeys unavailable")
		return
	}
	token := r.URL.Query().Get("token")
	u, err := s.auth.FinishLogin(w, r, token)
	if err != nil {
		writeError(w, http.StatusUnauthorized, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": true, "user": u})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if s.auth != nil {
		s.auth.Logout(w)
	}
	writeJSON(w, http.StatusOK, map[string]any{"authenticated": false})
}

func (s *Server) handleCreateReport(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(12 << 20); err != nil && !strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		writeError(w, http.StatusBadRequest, "invalid form payload")
		return
	}

	var user *model.User
	if s.auth != nil {
		user = s.auth.CurrentUser(r)
	}

	// Rate limiting & anti-bot enforcement.
	if s.antiBot != nil {
		ip := auth.ClientIP(r)
		if user != nil {
			if !s.antiBot.Allow("report:usr:"+user.ID, 10, 15*time.Minute) {
				writeError(w, http.StatusTooManyRequests, "rate limit exceeded; try again shortly")
				return
			}
		} else {
			if !s.antiBot.Allow("report:ip:"+ip, 3, 15*time.Minute) {
				writeError(w, http.StatusTooManyRequests, "anonymous rate limit exceeded (3 per 15 min)")
				return
			}
			salt := r.FormValue("pow_salt")
			nonce := r.FormValue("pow_nonce")
			sig := r.FormValue("pow_signature")
			exp, _ := strconv.ParseInt(r.FormValue("pow_expires_at"), 10, 64)
			if err := s.antiBot.VerifySolution(salt, nonce, sig, exp); err != nil {
				writeError(w, http.StatusForbidden, "anti-bot verification failed: "+err.Error())
				return
			}
		}
	}

	title := feeds.SanitizeText(r.FormValue("title"))
	summary := feeds.SanitizeText(r.FormValue("summary"))
	if len(title) < 6 || len(title) > 180 {
		writeError(w, http.StatusBadRequest, "title must be 6-180 characters")
		return
	}
	if len(summary) > 1200 {
		writeError(w, http.StatusBadRequest, "summary must be <= 1200 characters")
		return
	}

	domain := model.Domain(strings.ToUpper(strings.TrimSpace(r.FormValue("domain"))))
	switch domain {
	case model.DomainHazard, model.DomainHydro, model.DomainWeather, model.DomainTransit,
		model.DomainAviation, model.DomainCyber, model.DomainCivic, model.DomainInvestigation:
	default:
		domain = model.DomainCivic
	}

	postType := model.PostType(strings.ToUpper(strings.TrimSpace(r.FormValue("post_type"))))
	switch postType {
	case model.PostTypeLiveIncident, model.PostTypeInvestigativeBrief:
	case model.PostTypeOfficialBulletin, model.PostTypePressRelease:
		if user == nil || user.AuthorTier != model.AuthorTierVerified {
			writeError(w, http.StatusForbidden, "only Verified accounts can publish Official Bulletins or Press Releases")
			return
		}
	default:
		postType = model.PostTypeLiveIncident
	}

	sev, _ := strconv.Atoi(r.FormValue("severity"))
	if sev < 1 || sev > 5 {
		sev = 2
	}

	nonGeo := r.FormValue("non_geo") == "true" || r.FormValue("non_geo") == "1"
	var latPtr, lonPtr *float64
	topology := model.TopologyGeoPoint
	if nonGeo {
		topology = model.TopologyNonGeoSystemic
	} else {
		lat, err1 := strconv.ParseFloat(r.FormValue("lat"), 64)
		lon, err2 := strconv.ParseFloat(r.FormValue("lon"), 64)
		if err1 != nil || err2 != nil || lat < -90 || lat > 90 || lon < -180 || lon > 180 {
			writeError(w, http.StatusBadRequest, "valid lat/lon coordinates required unless non_geo=true")
			return
		}
		latPtr = feeds.PtrFloat(lat)
		lonPtr = feeds.PtrFloat(lon)
	}

	placeName := feeds.SanitizeText(r.FormValue("place_name"))
	if placeName == "" {
		if nonGeo {
			placeName = "Region-wide / Non-Geographic"
		} else {
			placeName = "Field Report"
		}
	}

	idBytes := make([]byte, 8)
	_, _ = rand.Read(idBytes)
	eventID := "urn:freq:report:" + hex.EncodeToString(idBytes)

	// Optional media attachment with SHA-256 + dHash duplicate check + EXIF stripping.
	var attachments []model.MediaAttachment
	if s.media != nil && r.MultipartForm != nil {
		if f, _, err := r.FormFile("file"); err == nil {
			defer f.Close()
			strip := r.FormValue("strip_metadata") != "false"
			captureMode := r.FormValue("capture_mode")
			att, err := s.media.Process(f, captureMode, strip)
			if err != nil {
				writeError(w, http.StatusBadRequest, err.Error())
				return
			}
			if dupEventID, err := s.store.FindMediaDuplicate(r.Context(), att.OriginalSHA256, att.DHash); err == nil && dupEventID != "" {
				att.DuplicateOfID = dupEventID
			}
			_ = s.store.IndexMedia(r.Context(), att.ID, eventID, att.OriginalSHA256, att.DHash)
			attachments = append(attachments, att)
		}
	}

	authorTier := model.AuthorTierAnonymous
	authorHandle := "Anonymous"
	sourceTier := model.SourceTierUnverifiedReport
	if user != nil {
		authorTier = user.AuthorTier
		authorHandle = user.Handle
		if user.AuthorTier == model.AuthorTierVerified {
			sourceTier = model.SourceTierCorroborated
		}
	}

	now := time.Now().UTC()
	ev := model.FrequencyEvent{
		ID:           eventID,
		FeedID:       "community-reports",
		PostType:     postType,
		Topology:     topology,
		Domain:       domain,
		Subtype:      "COMMUNITY_REPORT",
		Severity:     sev,
		Title:        title,
		Summary:      summary,
		Geometry: model.Geometry{
			Lat:        latPtr,
			Lon:        lonPtr,
			RegionTags: []string{"COMMUNITY"},
			PlaceName:  placeName,
		},
		SourceTier:   sourceTier,
		AuthorTier:   authorTier,
		AuthorHandle: authorHandle,
		Media:        attachments,
		Sources: []model.SourceRef{{
			ProviderID:  "community-reports",
			Name:        string(authorTier) + " (" + authorHandle + ")",
			URL:         "#event/" + eventID,
			FetchedAt:   now,
			ObservedAt:  now,
			LicenseTier: model.LicenseOpenCommercial,
			LicenseName: "Community Submission",
		}},
		OccurredAt: now,
		UpdatedAt:  now,
	}

	if err := s.store.InsertEvent(r.Context(), ev); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	if s.sse != nil {
		s.sse.Broadcast("report_created", map[string]any{"event_id": ev.ID, "source_tier": ev.SourceTier})
	}
	writeJSON(w, http.StatusCreated, ev)
}

func (s *Server) handleEventSignal(w http.ResponseWriter, r *http.Request) {
	eventID := r.PathValue("id")
	var body struct {
		Action       string `json:"action"` // "confirm", "resolve", "flag"
		PoWSalt      string `json:"pow_salt"`
		PoWNonce     string `json:"pow_nonce"`
		PoWSignature string `json:"pow_signature"`
		PoWExpiresAt int64  `json:"pow_expires_at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	switch body.Action {
	case "confirm", "resolve", "flag":
	default:
		writeError(w, http.StatusBadRequest, "action must be confirm, resolve, or flag")
		return
	}

	var user *model.User
	if s.auth != nil {
		user = s.auth.CurrentUser(r)
	}

	var actorKey string
	var actorTier model.AuthorTier
	if user != nil {
		actorKey = "usr:" + user.ID
		actorTier = user.AuthorTier
	} else {
		if s.antiBot != nil {
			if !s.antiBot.Allow("sig:ip:"+auth.ClientIP(r), 20, 15*time.Minute) {
				writeError(w, http.StatusTooManyRequests, "rate limit exceeded")
				return
			}
			if err := s.antiBot.VerifySolution(body.PoWSalt, body.PoWNonce, body.PoWSignature, body.PoWExpiresAt); err != nil {
				writeError(w, http.StatusForbidden, "anti-bot verification failed: "+err.Error())
				return
			}
			actorKey = s.antiBot.AnonActorKey(r)
		} else {
			actorKey = "anon:local"
		}
		actorTier = model.AuthorTierAnonymous
	}

	updated, err := s.store.RecordSignal(r.Context(), eventID, actorKey, actorTier, body.Action)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if s.sse != nil {
		s.sse.Broadcast("event_updated", map[string]any{"event_id": updated.ID, "community": updated.Community})
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleServeUpload(w http.ResponseWriter, r *http.Request) {
	if s.uploadDir == "" {
		http.NotFound(w, r)
		return
	}
	name := filepath.Base(r.PathValue("name"))
	if name == "." || name == "/" || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(strings.ToLower(name), ".pdf") {
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	}
	http.ServeFile(w, r, filepath.Join(s.uploadDir, name))
}

func (s *Server) handleDeleteEvent(w http.ResponseWriter, r *http.Request) {
	if s.auth == nil {
		writeError(w, http.StatusForbidden, "moderator auth required")
		return
	}
	u := s.auth.CurrentUser(r)
	if u == nil || u.AuthorTier != model.AuthorTierVerified {
		writeError(w, http.StatusForbidden, "only Verified accounts can remove reports")
		return
	}
	eventID := r.PathValue("id")
	ev, err := s.store.DeleteEvent(r.Context(), eventID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if s.sse != nil {
		s.sse.Broadcast("event_deleted", map[string]any{"event_id": ev.ID})
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": ev.ID})
}
