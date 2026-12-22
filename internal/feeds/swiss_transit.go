package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"time"

	"github.com/julianbrasse/frequency/internal/model"
)

type SwissTransitConnector struct{}

func (c SwissTransitConnector) Meta() ConnectorMeta {
	return ConnectorMeta{
		ID:           "ch-swiss-transit",
		Name:         "Swiss Rail Live Delays (transport.opendata.ch)",
		Domain:       model.DomainTransit,
		Regions:      []string{"CH", "DACH"},
		PollInterval: 2 * time.Minute,
		Timeout:      12 * time.Second,
		LicenseTier:  model.LicenseAttributionOrKey,
		LicenseName:  "Opendata.ch Transport API",
		SourceURL:    "https://transport.opendata.ch",
	}
}

type stationboardResp struct {
	Station struct {
		ID         string `json:"id"`
		Name       string `json:"name"`
		Coordinate struct {
			X float64 `json:"x"` // lat
			Y float64 `json:"y"` // lon
		} `json:"coordinate"`
	} `json:"station"`
	Stationboard []struct {
		Name     string `json:"name"`
		Category string `json:"category"`
		Number   string `json:"number"`
		Operator string `json:"operator"`
		To       string `json:"to"`
		Stop     struct {
			DepartureTimestamp int64  `json:"departureTimestamp"`
			Delay              *int   `json:"delay"`
			Platform           string `json:"platform"`
		} `json:"stop"`
	} `json:"stationboard"`
}

func (c SwissTransitConnector) Fetch(ctx context.Context, client *http.Client) ([]model.FrequencyEvent, error) {
	stations := []string{"Zürich HB", "Bern", "Basel SBB"}
	now := time.Now().UTC()
	var out []model.FrequencyEvent

	for _, stName := range stations {
		u := "https://transport.opendata.ch/v1/stationboard?station=" + url.QueryEscape(stName) + "&limit=20"
		req, err := NewRequest(ctx, u)
		if err != nil {
			continue
		}
		resp, err := client.Do(req)
		if err != nil {
			continue
		}
		var data stationboardResp
		err = json.NewDecoder(resp.Body).Decode(&data)
		resp.Body.Close()
		if err != nil || resp.StatusCode != http.StatusOK {
			continue
		}

		lat := data.Station.Coordinate.X
		lon := data.Station.Coordinate.Y
		if lat == 0 || lon == 0 {
			continue
		}

		delayedCount := 0
		for _, item := range data.Stationboard {
			if item.Stop.Delay == nil || *item.Stop.Delay < 3 {
				continue
			}
			delay := *item.Stop.Delay
			delayedCount++
			sev := 2
			if delay >= 15 {
				sev = 3
			}
			if delay >= 30 {
				sev = 4
			}

			occ := now
			if item.Stop.DepartureTimestamp > 0 {
				occ = time.Unix(item.Stop.DepartureTimestamp, 0).UTC()
			}
			line := fmt.Sprintf("%s %s", item.Category, item.Number)
			out = append(out, model.FrequencyEvent{
				ID:       fmt.Sprintf("urn:freq:sbb:%s:%s:%d", data.Station.ID, item.Name, item.Stop.DepartureTimestamp),
				FeedID:   c.Meta().ID,
				PostType: model.PostTypeLiveIncident,
				Topology: model.TopologyGeoCorridor,
				Domain:   model.DomainTransit,
				Subtype:  "RAIL_DELAY",
				Severity: sev,
				Title:    fmt.Sprintf("%s (+%d min) at %s → %s", line, delay, data.Station.Name, item.To),
				Summary:  fmt.Sprintf("Operator %s · Platform %s · Live departure delay of %d minutes.", item.Operator, item.Stop.Platform, delay),
				Geometry: model.Geometry{
					Lat:         PtrFloat(lat),
					Lon:         PtrFloat(lon),
					RegionTags:  []string{"CH", "DACH"},
					CorridorRef: line,
					PlaceName:   data.Station.Name,
				},
				RawMetrics: map[string]any{
					"delay_min": delay,
					"platform":  item.Stop.Platform,
					"operator":  item.Operator,
					"to":        item.To,
				},
				OccurredAt: occ,
				UpdatedAt:  now,
			})
		}

		// Always emit a calm operational heartbeat if a major hub has zero >=3 min delays.
		if delayedCount == 0 {
			out = append(out, model.FrequencyEvent{
				ID:       "urn:freq:sbb:normal:" + data.Station.ID,
				FeedID:   c.Meta().ID,
				PostType: model.PostTypeLiveIncident,
				Topology: model.TopologyGeoPoint,
				Domain:   model.DomainTransit,
				Subtype:  "RAIL_NOMINAL",
				Severity: 1,
				Title:    fmt.Sprintf("%s — Rail Operations Normal", data.Station.Name),
				Summary:  "No departures delayed by 3+ minutes across the next 20 scheduled trains.",
				Geometry: model.Geometry{
					Lat:        PtrFloat(lat),
					Lon:        PtrFloat(lon),
					RegionTags: []string{"CH", "DACH"},
					PlaceName:  data.Station.Name,
				},
				IsNominal:  true,
				OccurredAt: now,
				UpdatedAt:  now,
			})
		}
	}

	if len(out) == 0 {
		return nil, fmt.Errorf("no swiss transit stations returned data")
	}
	return out, nil
}
