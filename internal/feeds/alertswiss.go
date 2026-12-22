package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/julianbrasse/frequency/internal/model"
)

const alertswissURL = "https://www.alert.swiss/content/alertswiss-internet/en/home/_jcr_content/polyalert.alertswiss_alerts.actual.json"

type AlertswissConnector struct{}

func (c AlertswissConnector) Meta() ConnectorMeta {
	return ConnectorMeta{
		ID:           "ch-alertswiss",
		Name:         "Alertswiss Polyalert",
		Domain:       model.DomainHazard,
		Regions:      []string{"CH", "DACH"},
		PollInterval: 3 * time.Minute,
		Timeout:      12 * time.Second,
		LicenseTier:  model.LicenseOpenCommercial,
		LicenseName:  "BABS Official OGD",
		SourceURL:    "https://www.alert.swiss",
	}
}

type alertswissPayload struct {
	Alerts []struct {
		Identifier  string `json:"identifier"`
		Sent        string `json:"sent"`
		PublishDate string `json:"publishDate"`
		Severity    string `json:"severity"`
		Sender      string `json:"sender"`
		Link        string `json:"link"`
		Title       struct {
			Title string `json:"title"`
		} `json:"title"`
		Description struct {
			Description string `json:"description"`
		} `json:"description"`
		Areas []struct {
			Description struct {
				Description string `json:"description"`
			} `json:"description"`
			Polygons []struct {
				Coordinates [][]string `json:"coordinates"`
			} `json:"polygons"`
		} `json:"areas"`
	} `json:"alerts"`
}

func (c AlertswissConnector) Fetch(ctx context.Context, client *http.Client) ([]model.FrequencyEvent, error) {
	req, err := NewRequest(ctx, alertswissURL)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("alertswiss status %d", resp.StatusCode)
	}

	var data alertswissPayload
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	var out []model.FrequencyEvent

	for _, a := range data.Alerts {
		if a.Identifier == "" || strings.TrimSpace(a.Title.Title) == "" {
			continue
		}

		lat, lon := alertswissCentroid(a.Areas)
		place := "Switzerland"
		if len(a.Areas) > 0 && a.Areas[0].Description.Description != "" {
			place = a.Areas[0].Description.Description
		}

		occ := parseAlertswissTime(a.PublishDate, now)
		sev := mapAlertswissSeverity(a.Severity)

		link := a.Link
		if link == "" {
			link = "https://www.alert.swiss"
		}

		out = append(out, model.FrequencyEvent{
			ID:       "urn:freq:alertswiss:" + a.Identifier,
			FeedID:   c.Meta().ID,
			PostType: model.PostTypeOfficialBulletin,
			Topology: model.TopologyGeoPolygon,
			Domain:   model.DomainHazard,
			Subtype:  "CIVIL_ALERT",
			Severity: sev,
			Title:    strings.TrimSpace(a.Title.Title),
			Summary:  truncate(strings.TrimSpace(a.Description.Description), 320),
			Geometry: model.Geometry{
				Lat:        lat,
				Lon:        lon,
				RegionTags: []string{"CH", "DACH"},
				PlaceName:  place,
			},
			Sources: []model.SourceRef{{
				ProviderID:  c.Meta().ID,
				Name:        "Alertswiss (" + a.Sender + ")",
				URL:         link,
				FetchedAt:   now,
				ObservedAt:  occ,
				LicenseTier: c.Meta().LicenseTier,
				LicenseName: c.Meta().LicenseName,
			}},
			OccurredAt: occ,
			UpdatedAt:  now,
		})
	}
	return out, nil
}

func alertswissCentroid(areas []struct {
	Description struct {
		Description string `json:"description"`
	} `json:"description"`
	Polygons []struct {
		Coordinates [][]string `json:"coordinates"`
	} `json:"polygons"`
}) (*float64, *float64) {
	var sumLat, sumLon float64
	var count int
	for _, area := range areas {
		for _, poly := range area.Polygons {
			for _, pt := range poly.Coordinates {
				if len(pt) < 2 {
					continue
				}
				la, err1 := strconv.ParseFloat(pt[0], 64)
				lo, err2 := strconv.ParseFloat(pt[1], 64)
				if err1 == nil && err2 == nil {
					sumLat += la
					sumLon += lo
					count++
				}
			}
		}
	}
	if count == 0 {
		// Default Switzerland center when nationwide without polygon coordinates
		return PtrFloat(46.8182), PtrFloat(8.2275)
	}
	return PtrFloat(sumLat / float64(count)), PtrFloat(sumLon / float64(count))
}

func parseAlertswissTime(raw string, fallback time.Time) time.Time {
	// Example: "Fri, 22.05.2026, 16:07"
	layouts := []string{
		"Mon, 02.01.2006, 15:04",
		time.RFC3339,
	}
	for _, l := range layouts {
		if t, err := time.Parse(l, strings.TrimSpace(raw)); err == nil {
			return t.UTC()
		}
	}
	return fallback
}

func mapAlertswissSeverity(s string) int {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "extreme":
		return 5
	case "severe":
		return 4
	case "moderate":
		return 3
	case "minor":
		return 2
	default:
		return 2
	}
}

func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max-1]) + "…"
}
