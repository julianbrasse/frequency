package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/julianbrasse/frequency/internal/model"
)

const usgsAllDayURL = "https://earthquake.usgs.gov/earthquakes/feed/v1.0/summary/all_day.geojson"

type USGSQuakesConnector struct{}

func (c USGSQuakesConnector) Meta() ConnectorMeta {
	return ConnectorMeta{
		ID:           "global-usgs-quakes",
		Name:         "USGS Global Earthquakes",
		Domain:       model.DomainHazard,
		Regions:      []string{"GLOBAL"},
		PollInterval: 2 * time.Minute,
		Timeout:      12 * time.Second,
		LicenseTier:  model.LicenseOpenCommercial,
		LicenseName:  "US Public Domain (USGS)",
		SourceURL:    "https://earthquake.usgs.gov",
	}
}

type usgsResp struct {
	Features []struct {
		ID         string `json:"id"`
		Properties struct {
			Mag     *float64 `json:"mag"`
			Place   string   `json:"place"`
			TimeMS  int64    `json:"time"`
			URL     string   `json:"url"`
			Tsunami int      `json:"tsunami"`
			Status  string   `json:"status"`
		} `json:"properties"`
		Geometry struct {
			Coordinates []float64 `json:"coordinates"` // [lon, lat, depth_km]
		} `json:"geometry"`
	} `json:"features"`
}

func (c USGSQuakesConnector) Fetch(ctx context.Context, client *http.Client) ([]model.FrequencyEvent, error) {
	req, err := NewRequest(ctx, usgsAllDayURL)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("usgs status %d", resp.StatusCode)
	}

	var data usgsResp
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	var out []model.FrequencyEvent

	for _, f := range data.Features {
		if f.Properties.Mag == nil || len(f.Geometry.Coordinates) < 2 {
			continue
		}
		mag := *f.Properties.Mag
		// Keep signal clean: M2.5+ globally.
		if mag < 2.5 {
			continue
		}

		lon := f.Geometry.Coordinates[0]
		lat := f.Geometry.Coordinates[1]
		var depth float64
		if len(f.Geometry.Coordinates) >= 3 {
			depth = f.Geometry.Coordinates[2]
		}

		sev := 2
		switch {
		case mag >= 6.5:
			sev = 5
		case mag >= 5.5:
			sev = 4
		case mag >= 4.5:
			sev = 3
		}

		occ := time.UnixMilli(f.Properties.TimeMS).UTC()
		out = append(out, model.FrequencyEvent{
			ID:       "urn:freq:usgs:" + f.ID,
			FeedID:   c.Meta().ID,
			PostType: model.PostTypeLiveIncident,
			Topology: model.TopologyGeoPoint,
			Domain:   model.DomainHazard,
			Subtype:  "EARTHQUAKE",
			Severity: sev,
			Title:    fmt.Sprintf("M%.1f Earthquake — %s", mag, f.Properties.Place),
			Summary:  fmt.Sprintf("Magnitude %.1f at %.1f km depth (%s).", mag, depth, f.Properties.Status),
			Geometry: model.Geometry{
				Lat:        PtrFloat(lat),
				Lon:        PtrFloat(lon),
				RegionTags: []string{"GLOBAL"},
				PlaceName:  f.Properties.Place,
			},
			Sources: []model.SourceRef{{
				ProviderID:  c.Meta().ID,
				Name:        c.Meta().Name,
				URL:         f.Properties.URL,
				FetchedAt:   now,
				ObservedAt:  occ,
				LicenseTier: c.Meta().LicenseTier,
				LicenseName: c.Meta().LicenseName,
			}},
			RawMetrics: map[string]any{
				"magnitude": mag,
				"depth_km":  depth,
				"tsunami":   f.Properties.Tsunami == 1,
			},
			OccurredAt: occ,
			UpdatedAt:  now,
		})

		if len(out) >= 60 {
			break
		}
	}
	return out, nil
}
