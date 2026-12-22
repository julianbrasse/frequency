package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math/bits"
	"strconv"
	"time"

	"github.com/julianbrasse/frequency/internal/model"
)

// InsertEvent inserts or updates a single community/eyewitness event.
func (s *Store) InsertEvent(ctx context.Context, ev model.FrequencyEvent) error {
	if ev.UpdatedAt.IsZero() {
		ev.UpdatedAt = time.Now().UTC()
	}
	if ev.OccurredAt.IsZero() {
		ev.OccurredAt = ev.UpdatedAt
	}
	if ev.PostType == "" {
		ev.PostType = model.PostTypeLiveIncident
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		return err
	}

	var latVal, lonVal any
	if ev.Geometry.Lat != nil {
		latVal = *ev.Geometry.Lat
	}
	if ev.Geometry.Lon != nil {
		lonVal = *ev.Geometry.Lon
	}

	_, err = s.db.ExecContext(ctx, `
INSERT OR REPLACE INTO events (
	id, feed_id, post_type, topology, domain, severity, lat, lon, occurred_at, updated_at, payload_json
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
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
	)
	return err
}

// RecordSignal saves a user's Tune In (confirm), Resolved (resolve), or Tune Out (flag) signal
// and recalculates the event's community counts.
// Hard Separation Invariant: Crowd signals NEVER downgrade OFFICIAL_TELEMETRY events.
func (s *Store) RecordSignal(ctx context.Context, eventID, actorKey string, actorTier model.AuthorTier, action string) (*model.FrequencyEvent, error) {
	ev, err := s.GetEvent(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if ev == nil {
		return nil, fmt.Errorf("event not found")
	}

	_, err = s.db.ExecContext(ctx, `
INSERT INTO event_signals (event_id, actor_key, actor_tier, action, created_at)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(event_id, actor_key) DO UPDATE SET action = excluded.action, actor_tier = excluded.actor_tier, created_at = excluded.created_at`,
		eventID, actorKey, string(actorTier), action, time.Now().UTC().Format(time.RFC3339),
	)
	if err != nil {
		return nil, err
	}

	// Recompute community tallies and check account age / verified status for promotion.
	// Sybil guard: brand-new Passkey accounts (< 7 days old) count toward confirm_count
	// but cannot promote an UNVERIFIED_REPORT from Static into Stream.
	rows, err := s.db.QueryContext(ctx, `
SELECT s.action, s.actor_tier, COALESCE(u.created_at, '')
FROM event_signals s
LEFT JOIN users u ON s.actor_key = 'usr:' || u.id
WHERE s.event_id = ?`, eventID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var confirms, resolves, flags, agedPasskeyConfirms, verifiedConfirms int
	minAccountAge := time.Now().UTC().Add(-7 * 24 * time.Hour)
	for rows.Next() {
		var act, tier, createdStr string
		if err := rows.Scan(&act, &tier, &createdStr); err != nil {
			return nil, err
		}
		switch act {
		case "confirm":
			confirms++
			if tier == string(model.AuthorTierVerified) {
				verifiedConfirms++
			} else if tier == string(model.AuthorTierPseudonymous) {
				if createdAt, err := time.Parse(time.RFC3339, createdStr); err == nil && createdAt.Before(minAccountAge) {
					agedPasskeyConfirms++
				}
			}
		case "resolve":
			resolves++
		case "flag":
			flags++
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	ev.Community = model.CommunitySignals{
		ConfirmCount:  confirms,
		ResolvedCount: resolves,
		FlagCount:     flags,
	}

	// Deterministic promotion rule (Hard Separation: never touches OFFICIAL_TELEMETRY).
	if ev.SourceTier != model.SourceTierOfficialTelemetry {
		if (verifiedConfirms >= 1 || agedPasskeyConfirms >= 2) && flags == 0 {
			ev.SourceTier = model.SourceTierCorroborated
		} else if flags >= 2 && flags > confirms {
			ev.SourceTier = model.SourceTierContested
		}
	}
	ev.UpdatedAt = time.Now().UTC()

	if err := s.InsertEvent(ctx, *ev); err != nil {
		return nil, err
	}
	return ev, nil
}

// SetUserTier promotes or updates a user's verification tier and label (operator CLI / admin).
func (s *Store) SetUserTier(ctx context.Context, handle string, tier model.AuthorTier, label string) error {
	res, err := s.db.ExecContext(ctx, `UPDATE users SET author_tier = ?, verified_label = ? WHERE handle = ?`, string(tier), label, handle)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("user handle %q not found", handle)
	}
	return nil
}

// DeleteEvent removes an event and its signals/media index rows (moderation takedown).
// Returns the deleted event so callers can also remove any uploaded files on disk.
func (s *Store) DeleteEvent(ctx context.Context, eventID string) (*model.FrequencyEvent, error) {
	ev, err := s.GetEvent(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if ev == nil {
		return nil, fmt.Errorf("event %q not found", eventID)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	_, _ = tx.ExecContext(ctx, `DELETE FROM event_signals WHERE event_id = ?`, eventID)
	_, _ = tx.ExecContext(ctx, `DELETE FROM media_index WHERE event_id = ?`, eventID)
	if _, err := tx.ExecContext(ctx, `DELETE FROM events WHERE id = ?`, eventID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return ev, nil
}

// CreateUser inserts a new pseudonymous or verified user.
func (s *Store) CreateUser(ctx context.Context, u model.User) error {
	if u.CreatedAt.IsZero() {
		u.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO users (id, handle, author_tier, verified_label, created_at)
VALUES (?, ?, ?, ?, ?)`,
		u.ID, u.Handle, string(u.AuthorTier), u.VerifiedLabel, u.CreatedAt.UTC().Format(time.RFC3339),
	)
	return err
}

// GetUserByID fetches a user by ID.
func (s *Store) GetUserByID(ctx context.Context, id string) (*model.User, error) {
	return s.scanUser(s.db.QueryRowContext(ctx, `SELECT id, handle, author_tier, verified_label, created_at FROM users WHERE id = ?`, id))
}

// GetUserByHandle fetches a user by handle.
func (s *Store) GetUserByHandle(ctx context.Context, handle string) (*model.User, error) {
	return s.scanUser(s.db.QueryRowContext(ctx, `SELECT id, handle, author_tier, verified_label, created_at FROM users WHERE handle = ?`, handle))
}

func (s *Store) scanUser(row *sql.Row) (*model.User, error) {
	var u model.User
	var tier, ts string
	if err := row.Scan(&u.ID, &u.Handle, &tier, &u.VerifiedLabel, &ts); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	u.AuthorTier = model.AuthorTier(tier)
	if t, err := time.Parse(time.RFC3339, ts); err == nil {
		u.CreatedAt = t
	}
	return &u, nil
}

// SaveCredential stores a serialized WebAuthn credential for a user.
func (s *Store) SaveCredential(ctx context.Context, credID, userID string, credJSON []byte) error {
	_, err := s.db.ExecContext(ctx, `
INSERT OR REPLACE INTO passkey_credentials (credential_id, user_id, credential_json, created_at)
VALUES (?, ?, ?, ?)`,
		credID, userID, string(credJSON), time.Now().UTC().Format(time.RFC3339),
	)
	return err
}

// ListCredentialsByUser returns all raw JSON WebAuthn credentials for a user.
func (s *Store) ListCredentialsByUser(ctx context.Context, userID string) ([][]byte, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT credential_json FROM passkey_credentials WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out [][]byte
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		out = append(out, []byte(raw))
	}
	return out, rows.Err()
}

// IndexMedia records a media item's SHA-256 and perceptual dHash for duplicate detection.
func (s *Store) IndexMedia(ctx context.Context, mediaID, eventID, sha256Hex, dhashHex string) error {
	_, err := s.db.ExecContext(ctx, `
INSERT OR REPLACE INTO media_index (media_id, event_id, original_sha256, dhash, created_at)
VALUES (?, ?, ?, ?, ?)`,
		mediaID, eventID, sha256Hex, dhashHex, time.Now().UTC().Format(time.RFC3339),
	)
	return err
}

// FindMediaDuplicate checks for an exact SHA-256 match or a perceptual dHash match (Hamming <= 5 bits).
func (s *Store) FindMediaDuplicate(ctx context.Context, sha256Hex, dhashHex string) (string, error) {
	var existingEvent string
	err := s.db.QueryRowContext(ctx, `SELECT event_id FROM media_index WHERE original_sha256 = ? LIMIT 1`, sha256Hex).Scan(&existingEvent)
	if err == nil {
		return existingEvent, nil
	}
	if err != nil && err != sql.ErrNoRows {
		return "", err
	}

	if dhashHex == "" {
		return "", nil
	}
	target, err := strconv.ParseUint(dhashHex, 16, 64)
	if err != nil {
		return "", nil
	}

	rows, err := s.db.QueryContext(ctx, `SELECT event_id, dhash FROM media_index WHERE dhash != '' ORDER BY created_at DESC LIMIT 500`)
	if err != nil {
		return "", err
	}
	defer rows.Close()

	for rows.Next() {
		var evID, dh string
		if err := rows.Scan(&evID, &dh); err != nil {
			continue
		}
		v, err := strconv.ParseUint(dh, 16, 64)
		if err != nil {
			continue
		}
		if bits.OnesCount64(target^v) <= 5 {
			return evID, nil
		}
	}
	return "", rows.Err()
}
