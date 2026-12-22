package feeds

import (
	"context"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/julianbrasse/frequency/internal/model"
	"github.com/julianbrasse/frequency/internal/store"
)

// ConnectorMeta declares static properties for a pluggable 1-file feed connector.
type ConnectorMeta struct {
	ID           string
	Name         string
	Domain       model.Domain
	Regions      []string
	PollInterval time.Duration
	Timeout      time.Duration
	LicenseTier  model.LicenseTier
	LicenseName  string
	SourceURL    string
}

// FeedConnector is the minimal interface every data source implements.
// Adding a new feed to Frequency requires implementing this interface in a single file
// and registering it in registry.go.
type FeedConnector interface {
	Meta() ConnectorMeta
	Fetch(ctx context.Context, client *http.Client) ([]model.FrequencyEvent, error)
}

// Scheduler polls all registered FeedConnectors with singleflight isolation,
// exponential backoff circuit breakers, and explicit stale_since health reporting.
type Scheduler struct {
	store      *store.Store
	connectors []FeedConnector
	onUpdate   func(feedID string, count int)

	mu     sync.RWMutex
	health map[string]model.FeedHealth
}

// NewScheduler creates a feed scheduler for the given connectors.
func NewScheduler(st *store.Store, connectors []FeedConnector, onUpdate func(feedID string, count int)) *Scheduler {
	h := make(map[string]model.FeedHealth, len(connectors))
	for _, c := range connectors {
		m := c.Meta()
		h[m.ID] = model.FeedHealth{
			FeedID:      m.ID,
			Name:        m.Name,
			Domain:      m.Domain,
			Regions:     m.Regions,
			LicenseTier: m.LicenseTier,
			LicenseName: m.LicenseName,
			SourceURL:   m.SourceURL,
			Status:      "pending",
		}
	}
	return &Scheduler{
		store:      st,
		connectors: connectors,
		onUpdate:   onUpdate,
		health:     h,
	}
}

// Start launches background polling goroutines for all registered connectors.
func (s *Scheduler) Start(ctx context.Context) {
	for _, c := range s.connectors {
		conn := c
		go s.runConnector(ctx, conn)
	}
}

// RunOnce fetches all connectors once concurrently (useful for tests & CLI verification).
func (s *Scheduler) RunOnce(ctx context.Context) {
	var wg sync.WaitGroup
	for _, c := range s.connectors {
		wg.Add(1)
		go func(conn FeedConnector) {
			defer wg.Done()
			s.pollOnce(ctx, conn)
		}(c)
	}
	wg.Wait()
}

func (s *Scheduler) runConnector(ctx context.Context, conn FeedConnector) {
	meta := conn.Meta()
	interval := meta.PollInterval
	if interval <= 0 {
		interval = 2 * time.Minute
	}

	// Poll immediately on startup.
	s.pollOnce(ctx, conn)

	for {
		wait := interval
		s.mu.RLock()
		h := s.health[meta.ID]
		s.mu.RUnlock()

		// Exponential backoff when circuit breaker is open (>= 3 consecutive failures).
		if h.Failures >= 3 {
			backoff := 30 * time.Second * time.Duration(1<<min(h.Failures-3, 5))
			if backoff > 15*time.Minute {
				backoff = 15 * time.Minute
			}
			wait = backoff
		}

		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
			s.pollOnce(ctx, conn)
		}
	}
}

func (s *Scheduler) pollOnce(ctx context.Context, conn FeedConnector) {
	meta := conn.Meta()
	timeout := meta.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}

	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	client := &http.Client{Timeout: timeout}
	start := time.Now()
	now := start.UTC()

	events, err := conn.Fetch(reqCtx, client)
	latency := time.Since(start).Milliseconds()

	s.mu.Lock()
	h := s.health[meta.ID]
	h.LastAttempt = &now
	h.LatencyMS = latency

	if err != nil {
		h.Failures++
		h.LastError = err.Error()
		if h.StaleSince == nil {
			t := now
			h.StaleSince = &t
		}
		if h.Failures >= 3 {
			h.Status = "circuit_open"
		} else {
			h.Status = "degraded"
		}
		s.health[meta.ID] = h
		s.mu.Unlock()

		log.Printf("[feed:%s] error (%dms, failures=%d): %v", meta.ID, latency, h.Failures, err)
		_ = s.store.SaveFeedHealth(context.Background(), h)
		return
	}

	// Stamp canonical provenance defaults on any omitted fields.
	for i := range events {
		if events[i].FeedID == "" {
			events[i].FeedID = meta.ID
		}
		if events[i].SourceTier == "" {
			events[i].SourceTier = model.SourceTierOfficialTelemetry
		}
		if events[i].AuthorTier == "" {
			events[i].AuthorTier = model.AuthorTierSystem
		}
		if len(events[i].Sources) == 0 {
			events[i].Sources = []model.SourceRef{{
				ProviderID:  meta.ID,
				Name:        meta.Name,
				URL:         meta.SourceURL,
				FetchedAt:   now,
				ObservedAt:  events[i].OccurredAt,
				LicenseTier: meta.LicenseTier,
				LicenseName: meta.LicenseName,
			}}
		}
	}

	if err := s.store.ReplaceFeedEvents(context.Background(), meta.ID, events); err != nil {
		h.Failures++
		h.LastError = "store error: " + err.Error()
		h.Status = "degraded"
		s.health[meta.ID] = h
		s.mu.Unlock()
		log.Printf("[feed:%s] store error: %v", meta.ID, err)
		_ = s.store.SaveFeedHealth(context.Background(), h)
		return
	}

	h.Failures = 0
	h.LastError = ""
	h.StaleSince = nil
	h.LastSuccess = &now
	h.EventCount = len(events)
	h.Status = "ok"
	s.health[meta.ID] = h
	s.mu.Unlock()

	_ = s.store.SaveFeedHealth(context.Background(), h)
	log.Printf("[feed:%s] ok (%d events, %dms)", meta.ID, len(events), latency)

	if s.onUpdate != nil {
		s.onUpdate(meta.ID, len(events))
	}
}

// PtrFloat returns a pointer to a float64 (helper for explicit coordinates).
func PtrFloat(v float64) *float64 {
	return &v
}

// NewRequest builds an HTTP GET request with Frequency's transparent User-Agent.
func NewRequest(ctx context.Context, url string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Frequency-OSINT/0.1 (+https://github.com/julianbrasse/frequency)")
	req.Header.Set("Accept", "application/json, */*;q=0.8")
	return req, nil
}

// SanitizeText strips basic HTML tags (such as <br/> from Alertswiss) and normalizes whitespace.
func SanitizeText(s string) string {
	var b []rune
	inTag := false
	for _, r := range s {
		switch r {
		case '<':
			inTag = true
			b = append(b, ' ')
		case '>':
			inTag = false
		default:
			if !inTag {
				if r == '\n' || r == '\r' || r == '\t' {
					b = append(b, ' ')
				} else {
					b = append(b, r)
				}
			}
		}
	}
	// Collapse repeated spaces
	var out []rune
	prevSpace := true
	for _, r := range b {
		if r == ' ' {
			if !prevSpace {
				out = append(out, r)
			}
			prevSpace = true
		} else {
			out = append(out, r)
			prevSpace = false
		}
	}
	if len(out) > 0 && out[len(out)-1] == ' ' {
		out = out[:len(out)-1]
	}
	return string(out)
}
