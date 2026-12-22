package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/julianbrasse/frequency/internal/model"
)

// Store manages SQLite persistence for events and feed health.
type Store struct {
	db *sql.DB
}

// EventQuery specifies deterministic filters for listing events.
type EventQuery struct {
	View        string // "stream", "radar", "static", "digital", or "" (all)
	Domain      string
	Topology    string
	PostType    string
	Query       string
	MinSeverity int
	Lat         *float64
	Lon         *float64
	RadiusKM    float64 // 0 means no spatial filter (global)
	Limit       int
}

// Open initializes the SQLite database and runs idempotent schema migrations.
func Open(path string) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}

	dsn := path
	if path != ":memory:" {
		dsn = path + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1) // SQLite single-writer safety

	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the underlying SQLite connection.
func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS events (
	id TEXT PRIMARY KEY,
	feed_id TEXT NOT NULL,
	post_type TEXT NOT NULL,
	topology TEXT NOT NULL,
	domain TEXT NOT NULL,
	severity INTEGER NOT NULL,
	lat REAL,
	lon REAL,
	occurred_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	payload_json TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_events_feed ON events(feed_id);
CREATE INDEX IF NOT EXISTS idx_events_domain ON events(domain);
CREATE INDEX IF NOT EXISTS idx_events_topology ON events(topology);
CREATE INDEX IF NOT EXISTS idx_events_occurred ON events(occurred_at DESC);

CREATE TABLE IF NOT EXISTS feed_health (
	feed_id TEXT PRIMARY KEY,
	payload_json TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS users (
	id TEXT PRIMARY KEY,
	handle TEXT UNIQUE NOT NULL,
	author_tier TEXT NOT NULL,
	verified_label TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS passkey_credentials (
	credential_id TEXT PRIMARY KEY,
	user_id TEXT NOT NULL,
	credential_json TEXT NOT NULL,
	created_at TEXT NOT NULL,
	FOREIGN KEY(user_id) REFERENCES users(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_creds_user ON passkey_credentials(user_id);

CREATE TABLE IF NOT EXISTS event_signals (
	event_id TEXT NOT NULL,
	actor_key TEXT NOT NULL,
	actor_tier TEXT NOT NULL,
	action TEXT NOT NULL, -- 'confirm', 'resolve', 'flag'
	created_at TEXT NOT NULL,
	PRIMARY KEY (event_id, actor_key)
);

CREATE TABLE IF NOT EXISTS media_index (
	media_id TEXT PRIMARY KEY,
	event_id TEXT NOT NULL,
	original_sha256 TEXT NOT NULL,
	dhash TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_media_sha256 ON media_index(original_sha256);
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate sqlite: %w", err)
	}
	return nil
}

// ReplaceFeedEvents atomically replaces the active event snapshot for a single feed.
func (s *Store) ReplaceFeedEvents(ctx context.Context, feedID string, events []model.FrequencyEvent) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `DELETE FROM events WHERE feed_id = ?`, feedID); err != nil {
		return fmt.Errorf("clear feed %s: %w", feedID, err)
	}

	stmt, err := tx.PrepareContext(ctx, `
INSERT OR REPLACE INTO events (
	id, feed_id, post_type, topology, domain, severity, lat, lon, occurred_at, updated_at, payload_json
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, ev := range events {
		if ev.FeedID == "" {
			ev.FeedID = feedID
		}
		if ev.PostType == "" {
			ev.PostType = model.PostTypeLiveIncident
		}
		if ev.UpdatedAt.IsZero() {
			ev.UpdatedAt = time.Now().UTC()
		}
		if ev.OccurredAt.IsZero() {
			ev.OccurredAt = ev.UpdatedAt
		}
		payload, err := json.Marshal(ev)
		if err != nil {
			return fmt.Errorf("marshal event %s: %w", ev.ID, err)
		}

		var latVal, lonVal any
		if ev.Geometry.Lat != nil {
			latVal = *ev.Geometry.Lat
		}
		if ev.Geometry.Lon != nil {
			lonVal = *ev.Geometry.Lon
		}

		if _, err := stmt.ExecContext(
			ctx,
			ev.ID,
			ev.FeedID,
			string(ev.PostType),
			string(ev.Topology),
			string(ev.Domain),
			ev.Severity,
			latVal,
			lonVal,
			ev.OccurredAt.UTC().Format(time.RFC3339),
			ev.UpdatedAt.UTC().Format(time.RFC3339),
			string(payload),
		); err != nil {
			return fmt.Errorf("insert event %s: %w", ev.ID, err)
		}
	}

	return tx.Commit()
}

// QueryEvents returns events matching the deterministic filters, ordered newest first.
func (s *Store) QueryEvents(ctx context.Context, q EventQuery) ([]model.FrequencyEvent, error) {
	var clauses []string
	var args []any

	if q.Domain != "" && q.Domain != "ALL" {
		clauses = append(clauses, "domain = ?")
		args = append(args, strings.ToUpper(q.Domain))
	}
	if q.Topology != "" {
		clauses = append(clauses, "topology = ?")
		args = append(args, strings.ToUpper(q.Topology))
	}
	if q.PostType != "" {
		clauses = append(clauses, "post_type = ?")
		args = append(args, strings.ToUpper(q.PostType))
	}
	if q.MinSeverity > 0 {
		clauses = append(clauses, "severity >= ?")
		args = append(args, q.MinSeverity)
	}

	sqlQuery := "SELECT payload_json FROM events"
	if len(clauses) > 0 {
		sqlQuery += " WHERE " + strings.Join(clauses, " AND ")
	}
	sqlQuery += " ORDER BY occurred_at DESC"

	rows, err := s.db.QueryContext(ctx, sqlQuery, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	limit := q.Limit
	if limit <= 0 || limit > 500 {
		limit = 250
	}

	search := strings.ToLower(strings.TrimSpace(q.Query))
	var out []model.FrequencyEvent

	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var ev model.FrequencyEvent
		if err := json.Unmarshal([]byte(raw), &ev); err != nil {
			continue
		}

		if !matchesView(ev, q.View) {
			continue
		}

		if search != "" {
			haystack := strings.ToLower(ev.Title + " " + ev.Summary + " " + ev.Geometry.PlaceName + " " + ev.Subtype)
			if !strings.Contains(haystack, search) {
				continue
			}
		}

		if q.Lat != nil && q.Lon != nil && q.RadiusKM > 0 {
			// Borderless systemic events (cloud outages, critical CVEs) have no single GPS pin;
			// include them in Stream/Static regardless of local radius, while Radar stays strictly spatial.
			if ev.Topology == model.TopologyNonGeoSystemic {
				if strings.ToLower(q.View) == "radar" {
					continue
				}
			} else {
				if ev.Geometry.Lat == nil || ev.Geometry.Lon == nil {
					continue
				}
				if HaversineKM(*q.Lat, *q.Lon, *ev.Geometry.Lat, *ev.Geometry.Lon) > q.RadiusKM {
					continue
				}
			}
		}

		out = append(out, ev)
		if len(out) >= limit {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func matchesView(ev model.FrequencyEvent, view string) bool {
	switch strings.ToLower(strings.TrimSpace(view)) {
	case "stream":
		// Stream: verified/corroborated real events only (no nominal sensor heartbeats, no unverified raw tips).
		if ev.IsNominal {
			return false
		}
		if ev.SourceTier == model.SourceTierUnverifiedReport {
			return false
		}
		return true
	case "radar":
		// Radar: all geolocated events including quiet baseline Live Nodes.
		return ev.Geometry.Lat != nil && ev.Geometry.Lon != nil
	case "static", "":
		// Static: pure, unfiltered chronological firehose of everything.
		return true
	default:
		return true
	}
}

// GetEvent fetches a single event by ID.
func (s *Store) GetEvent(ctx context.Context, id string) (*model.FrequencyEvent, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, `SELECT payload_json FROM events WHERE id = ?`, id).Scan(&raw)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ev model.FrequencyEvent
	if err := json.Unmarshal([]byte(raw), &ev); err != nil {
		return nil, err
	}
	return &ev, nil
}

// SaveFeedHealth persists the latest health snapshot of a feed connector.
func (s *Store) SaveFeedHealth(ctx context.Context, h model.FeedHealth) error {
	payload, err := json.Marshal(h)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(
		ctx,
		`INSERT OR REPLACE INTO feed_health (feed_id, payload_json, updated_at) VALUES (?, ?, ?)`,
		h.FeedID,
		string(payload),
		time.Now().UTC().Format(time.RFC3339),
	)
	return err
}

// ListFeedHealth returns all known feed connector health states sorted by FeedID.
func (s *Store) ListFeedHealth(ctx context.Context) ([]model.FeedHealth, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT payload_json FROM feed_health ORDER BY feed_id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []model.FeedHealth
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var h model.FeedHealth
		if err := json.Unmarshal([]byte(raw), &h); err != nil {
			continue
		}
		list = append(list, h)
	}
	sort.Slice(list, func(i, j int) bool {
		return list[i].FeedID < list[j].FeedID
	})
	return list, rows.Err()
}

// HaversineKM computes great-circle distance in kilometers between two WGS84 points.
func HaversineKM(lat1, lon1, lat2, lon2 float64) float64 {
	const earthRadiusKM = 6371.0
	dLat := (lat2 - lat1) * math.Pi / 180.0
	dLon := (lon2 - lon1) * math.Pi / 180.0
	rLat1 := lat1 * math.Pi / 180.0
	rLat2 := lat2 * math.Pi / 180.0

	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(rLat1)*math.Cos(rLat2)*math.Sin(dLon/2)*math.Sin(dLon/2)
	c := 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
	return earthRadiusKM * c
}
