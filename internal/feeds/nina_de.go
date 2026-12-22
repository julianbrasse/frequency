package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/julianbrasse/frequency/internal/model"
)

const ninaMowasURL = "https://warnung.bund.de/api31/mowas/mapData.json"

// Fallback centroids by German Bundesland prefix in MOWAS IDs (e.g. "mow.DE-SL-...").
var deStateCoords = map[string][2]float64{
	"DE-BW": {48.6616, 9.3501},
	"DE-BY": {48.7904, 11.4979},
	"DE-BE": {52.5200, 13.4050},
	"DE-BB": {52.4125, 12.5316},
	"DE-HB": {53.0793, 8.8017},
	"DE-HH": {53.5511, 9.9937},
	"DE-HE": {50.6521, 9.1624},
	"DE-MV": {53.6127, 12.4296},
	"DE-NI": {52.6367, 9.8451},
	"DE-NW": {51.4332, 7.6616},
	"DE-RP": {50.1183, 7.3090},
	"DE-SL": {49.3964, 7.0230},
	"DE-SN": {51.1045, 13.2017},
	"DE-ST": {51.9503, 11.6923},
	"DE-SH": {54.2194, 9.6961},
	"DE-TH": {50.9848, 11.0299},
}

type NinaDEConnector struct{}

func (c NinaDEConnector) Meta() ConnectorMeta {
	return ConnectorMeta{
		ID:           "de-nina-mowas",
		Name:         "Germany NINA / MOWAS Civil Alerts",
		Domain:       model.DomainHazard,
		Regions:      []string{"DE", "DACH"},
		PollInterval: 3 * time.Minute,
		Timeout:      12 * time.Second,
		LicenseTier:  model.LicenseOpenCommercial,
		LicenseName:  "DL-DE-BY-2.0 (BBK)",
		SourceURL:    "https://warnung.bund.de",
	}
}

type ninaItem struct {
	ID        string            `json:"id"`
	StartDate string            `json:"startDate"`
	Severity  string            `json:"severity"`
	Urgency   string            `json:"urgency"`
	Type      string            `json:"type"`
	I18nTitle map[string]string `json:"i18nTitle"`
}

func (c NinaDEConnector) Fetch(ctx context.Context, client *http.Client) ([]model.FrequencyEvent, error) {
	req, err := NewRequest(ctx, ninaMowasURL)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("nina mowas status %d", resp.StatusCode)
	}

	var items []ninaItem
	if err := json.NewDecoder(resp.Body).Decode(&items); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	var out []model.FrequencyEvent

	for _, it := range items {
		title := it.I18nTitle["en"]
		if title == "" {
			title = it.I18nTitle["de"]
		}
		if title == "" {
			continue
		}

		lat, lon, stateName := ninaCoords(it.ID)
		occ := now
		if t, err := time.Parse(time.RFC3339, it.StartDate); err == nil {
			occ = t.UTC()
		}

		summary := it.I18nTitle["de"]
		if summary == title {
			summary = fmt.Sprintf("BBK MOWAS %s · Urgency: %s · Severity: %s", it.Type, it.Urgency, it.Severity)
		}

		out = append(out, model.FrequencyEvent{
			ID:       "urn:freq:nina:" + it.ID,
			FeedID:   c.Meta().ID,
			PostType: model.PostTypeOfficialBulletin,
			Topology: model.TopologyGeoPolygon,
			Domain:   model.DomainHazard,
			Subtype:  "CIVIL_ALERT",
			Severity: mapAlertswissSeverity(it.Severity),
			Title:    strings.TrimSpace(title),
			Summary:  truncate(strings.TrimSpace(summary), 300),
			Geometry: model.Geometry{
				Lat:        PtrFloat(lat),
				Lon:        PtrFloat(lon),
				RegionTags: []string{"DE", "DACH"},
				PlaceName:  stateName,
			},
			Sources: []model.SourceRef{{
				ProviderID:  c.Meta().ID,
				Name:        c.Meta().Name,
				URL:         "https://warnung.bund.de/meldungen/" + it.ID,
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

func ninaCoords(id string) (float64, float64, string) {
	for code, ll := range deStateCoords {
		if strings.Contains(id, code) {
			return ll[0], ll[1], "Germany (" + code + ")"
		}
	}
	return 51.1657, 10.4515, "Germany"
}
