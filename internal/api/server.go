package api

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"strconv"
	"time"

	"github.com/julianbrasse/frequency/internal/auth"
	"github.com/julianbrasse/frequency/internal/media"
	"github.com/julianbrasse/frequency/internal/store"
)

// Server wires REST endpoints, SSE streaming, Passkey auth, media uploads, and embedded static assets.
type Server struct {
	store     *store.Store
	sse       *SSEHub
	static    fs.FS
	auth      *auth.Service
	antiBot   *auth.AntiBot
	media     *media.Processor
	uploadDir string
}

func NewServer(st *store.Store, sse *SSEHub, staticFS fs.FS) *Server {
	return &Server{
		store:  st,
		sse:    sse,
		static: staticFS,
	}
}

// WithCommunity attaches Passkey auth, PoW anti-bot, and media upload storage to the server.
func (s *Server) WithCommunity(authSvc *auth.Service, antiBot *auth.AntiBot, mediaProc *media.Processor, uploadDir string) *Server {
	s.auth = authSvc
	s.antiBot = antiBot
	s.media = mediaProc
	s.uploadDir = uploadDir
	return s
}

// Handler returns the root http.Handler with security headers.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/events", s.handleListEvents)
	mux.HandleFunc("GET /api/events/{id}", s.handleGetEvent)
	mux.HandleFunc("DELETE /api/events/{id}", s.handleDeleteEvent)
	mux.HandleFunc("POST /api/events/{id}/signal", s.handleEventSignal)
	mux.HandleFunc("POST /api/reports", s.handleCreateReport)
	mux.HandleFunc("GET /api/feeds", s.handleListFeeds)
	mux.HandleFunc("GET /api/challenge", s.handleChallenge)
	mux.HandleFunc("GET /api/auth/me", s.handleAuthMe)
	mux.HandleFunc("POST /api/auth/register/begin", s.handleRegisterBegin)
	mux.HandleFunc("POST /api/auth/register/finish", s.handleRegisterFinish)
	mux.HandleFunc("POST /api/auth/login/begin", s.handleLoginBegin)
	mux.HandleFunc("POST /api/auth/login/finish", s.handleLoginFinish)
	mux.HandleFunc("POST /api/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /uploads/{name}", s.handleServeUpload)
	mux.Handle("GET /api/stream", s.sse)

	if s.static != nil {
		fileServer := http.FileServer(http.FS(s.static))
		mux.Handle("/", fileServer)
	}

	return securityHeaders(mux)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	feeds, err := s.store.ListFeedHealth(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	okCount := 0
	totalEvents := 0
	for _, f := range feeds {
		if f.Status == "ok" {
			okCount++
		}
		totalEvents += f.EventCount
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":       "ok",
		"timestamp":    time.Now().UTC().Format(time.RFC3339),
		"feeds_total":  len(feeds),
		"feeds_ok":     okCount,
		"events_total": totalEvents,
	})
}

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	eq := store.EventQuery{
		View:     q.Get("view"),
		Domain:   q.Get("domain"),
		Topology: q.Get("topology"),
		PostType: q.Get("post_type"),
		Query:    q.Get("q"),
	}

	if v, err := strconv.Atoi(q.Get("min_severity")); err == nil && v > 0 {
		eq.MinSeverity = v
	}
	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 {
		eq.Limit = v
	}
	if latStr, lonStr, radStr := q.Get("lat"), q.Get("lon"), q.Get("radius_km"); latStr != "" && lonStr != "" && radStr != "" {
		if lat, err1 := strconv.ParseFloat(latStr, 64); err1 == nil {
			if lon, err2 := strconv.ParseFloat(lonStr, 64); err2 == nil {
				if rad, err3 := strconv.ParseFloat(radStr, 64); err3 == nil && rad > 0 {
					eq.Lat = &lat
					eq.Lon = &lon
					eq.RadiusKM = rad
				}
			}
		}
	}

	events, err := s.store.QueryEvents(r.Context(), eq)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"count":  len(events),
		"events": events,
	})
}

func (s *Server) handleGetEvent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ev, err := s.store.GetEvent(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if ev == nil {
		writeError(w, http.StatusNotFound, "event not found")
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

func (s *Server) handleListFeeds(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.ListFeedHealth(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"count": len(list),
		"feeds": list,
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}
