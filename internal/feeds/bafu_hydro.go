package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/julianbrasse/frequency/internal/model"
)

const bafuHydroURL = "https://api.existenz.ch/apiv1/hydro/latest?locations=2099,2243,2135,2018&parameters=flow,height"

type bafuStation struct {
	ID         string
	Name       string
	River      string
	Lat        float64
	Lon        float64
	WarnFlowM3 float64
}

var bafuStations = map[string]bafuStation{
	"2099": {ID: "2099", Name: "Zürich, Unterhard", River: "Limmat", Lat: 47.3895, Lon: 8.5186, WarnFlowM3: 250},
	"2243": {ID: "2243", Name: "Basel, Rheinhalle", River: "Rhine", Lat: 47.5594, Lon: 7.6164, WarnFlowM3: 2600},
	"2135": {ID: "2135", Name: "Bern, Schönau", River: "Aare", Lat: 46.9333, Lon: 7.4486, WarnFlowM3: 400},
	"2018": {ID: "2018", Name: "Rekingen", River: "Rhine", Lat: 47.5711, Lon: 8.3278, WarnFlowM3: 1100},
}

type BAFUHydroConnector struct{}

func (c BAFUHydroConnector) Meta() ConnectorMeta {
	return ConnectorMeta{
		ID:           "ch-bafu-hydro",
		Name:         "BAFU Swiss River Gauges (Existenz.ch)",
		Domain:       model.DomainHydro,
		Regions:      []string{"CH", "DACH"},
		PollInterval: 5 * time.Minute,
		Timeout:      12 * time.Second,
		LicenseTier:  model.LicenseOpenCommercial,
		LicenseName:  "BAFU OGD / Existenz.ch",
		SourceURL:    "https://www.hydrodaten.admin.ch",
	}
}

type bafuResp struct {
	Payload []struct {
		Timestamp int64   `json:"timestamp"`
		Loc       string  `json:"loc"`
		Par       string  `json:"par"`
		Val       float64 `json:"val"`
	} `json:"payload"`
}

func (c BAFUHydroConnector) Fetch(ctx context.Context, client *http.Client) ([]model.FrequencyEvent, error) {
	req, err := NewRequest(ctx, bafuHydroURL)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("bafu hydro status %d", resp.StatusCode)
	}

	var data bafuResp
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}

	type reading struct {
		flow   *float64
		height *float64
		ts     int64
	}
	byLoc := make(map[string]*reading)
	for _, p := range data.Payload {
		r, ok := byLoc[p.Loc]
		if !ok {
			r = &reading{}
			byLoc[p.Loc] = r
		}
		if p.Timestamp > r.ts {
			r.ts = p.Timestamp
		}
		v := p.Val
		switch p.Par {
		case "flow":
			r.flow = &v
		case "height":
			r.height = &v
		}
	}

	now := time.Now().UTC()
	var out []model.FrequencyEvent
	for locID, r := range byLoc {
		st, ok := bafuStations[locID]
		if !ok {
			continue
		}
		occ := now
		if r.ts > 0 {
			occ = time.Unix(r.ts, 0).UTC()
		}

		sev := 1
		metrics := map[string]any{"station_id": st.ID, "river": st.River}
		summaryParts := fmt.Sprintf("BAFU station %s (%s).", st.Name, st.River)
		if r.flow != nil {
			metrics["flow_m3s"] = *r.flow
			summaryParts += fmt.Sprintf(" Flow: %.1f m³/s.", *r.flow)
			if *r.flow >= st.WarnFlowM3 {
				sev = 4
			} else if *r.flow >= st.WarnFlowM3*0.75 {
				sev = 2
			}
		}
		if r.height != nil {
			metrics["level_masl"] = *r.height
			summaryParts += fmt.Sprintf(" Level: %.2f m a.s.l.", *r.height)
		}

		out = append(out, model.FrequencyEvent{
			ID:       "urn:freq:bafu:" + st.ID,
			FeedID:   c.Meta().ID,
			PostType: model.PostTypeLiveIncident,
			Topology: model.TopologyGeoPoint,
			Domain:   model.DomainHydro,
			Subtype:  "RIVER_GAUGE",
			Severity: sev,
			Title:    fmt.Sprintf("%s Gauge — %s", st.River, st.Name),
			Summary:  summaryParts,
			Geometry: model.Geometry{
				Lat:        PtrFloat(st.Lat),
				Lon:        PtrFloat(st.Lon),
				RegionTags: []string{"CH", "DACH"},
				PlaceName:  st.Name,
			},
			Sources: []model.SourceRef{{
				ProviderID:  c.Meta().ID,
				Name:        c.Meta().Name,
				URL:         "https://www.hydrodaten.admin.ch/en/seen-und-fluesse/stationen-und-daten/" + st.ID,
				FetchedAt:   now,
				ObservedAt:  occ,
				LicenseTier: c.Meta().LicenseTier,
				LicenseName: c.Meta().LicenseName,
			}},
			RawMetrics: metrics,
			IsNominal:  sev == 1,
			OccurredAt: occ,
			UpdatedAt:  now,
		})
	}
	return out, nil
}
