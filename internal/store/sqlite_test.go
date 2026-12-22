package store

import (
	"context"
	"testing"
	"time"

	"github.com/julianbrasse/frequency/internal/model"
)

func ptr(v float64) *float64 { return &v }

func TestStoreReplaceAndQuery(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open memory store: %v", err)
	}
	defer st.Close()

	ctx := context.Background()
	now := time.Now().UTC()

	events := []model.FrequencyEvent{
		{
			ID:       "urn:freq:test:zurich",
			FeedID:   "test-feed",
			PostType: model.PostTypeOfficialBulletin,
			Topology: model.TopologyGeoPoint,
			Domain:   model.DomainHazard,
			Subtype:  "CIVIL_ALERT",
			Severity: 4,
			Title:    "Zurich Alert",
			Summary:  "Test alert in Zurich",
			Geometry: model.Geometry{Lat: ptr(47.3769), Lon: ptr(8.5417), PlaceName: "Zürich"},
			OccurredAt: now,
			UpdatedAt:  now,
		},
		{
			ID:       "urn:freq:test:cve",
			FeedID:   "test-feed",
			PostType: model.PostTypePressRelease,
			Topology: model.TopologyNonGeoSystemic,
			Domain:   model.DomainCyber,
			Subtype:  "CLOUD_OUTAGE",
			Severity: 5,
			Title:    "Global Outage",
			Summary:  "Company press release about outage",
			Geometry: model.Geometry{PlaceName: "Global"},
			OccurredAt: now.Add(-time.Minute),
			UpdatedAt:  now,
		},
	}

	if err := st.ReplaceFeedEvents(ctx, "test-feed", events); err != nil {
		t.Fatalf("ReplaceFeedEvents: %v", err)
	}

	// Radar view with spatial radius around Zurich should return only the geolocated Zurich event.
	gotLocal, err := st.QueryEvents(ctx, EventQuery{
		View:     "radar",
		Lat:      ptr(47.38),
		Lon:      ptr(8.54),
		RadiusKM: 10,
	})
	if err != nil {
		t.Fatalf("QueryEvents local: %v", err)
	}
	if len(gotLocal) != 1 || gotLocal[0].ID != "urn:freq:test:zurich" {
		t.Fatalf("expected 1 Zurich event on radar, got %d", len(gotLocal))
	}

	// Stream view around Zurich includes local events AND borderless NON_GEO_SYSTEMIC events.
	gotStream, err := st.QueryEvents(ctx, EventQuery{
		View:     "stream",
		Lat:      ptr(47.38),
		Lon:      ptr(8.54),
		RadiusKM: 10,
	})
	if err != nil {
		t.Fatalf("QueryEvents stream: %v", err)
	}
	if len(gotStream) != 2 {
		t.Fatalf("expected 2 events in stream (local + non-geo), got %d", len(gotStream))
	}

	// PostType PRESS_RELEASE filter should return only the press release.
	gotPress, err := st.QueryEvents(ctx, EventQuery{
		PostType: string(model.PostTypePressRelease),
	})
	if err != nil {
		t.Fatalf("QueryEvents press: %v", err)
	}
	if len(gotPress) != 1 || gotPress[0].ID != "urn:freq:test:cve" {
		t.Fatalf("expected 1 press release event, got %d", len(gotPress))
	}
}
