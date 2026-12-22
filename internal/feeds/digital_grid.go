package feeds

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/julianbrasse/frequency/internal/model"
)

const (
	cisaKEVURL          = "https://www.cisa.gov/sites/default/files/feeds/known_exploited_vulnerabilities.json"
	cloudflareStatusURL = "https://www.cloudflarestatus.com/api/v2/summary.json"
)

type DigitalGridConnector struct{}

func (c DigitalGridConnector) Meta() ConnectorMeta {
	return ConnectorMeta{
		ID:           "global-digital-grid",
		Name:         "Digital Grid (CISA KEV & Cloud Status)",
		Domain:       model.DomainCyber,
		Regions:      []string{"GLOBAL"},
		PollInterval: 10 * time.Minute,
		Timeout:      15 * time.Second,
		LicenseTier:  model.LicenseOpenCommercial,
		LicenseName:  "US Public Domain (CISA) / Public Status",
		SourceURL:    "https://www.cisa.gov/known-exploited-vulnerabilities-catalog",
	}
}

type cisaResp struct {
	Vulnerabilities []struct {
		CVEID             string `json:"cveID"`
		VendorProject     string `json:"vendorProject"`
		Product           string `json:"product"`
		VulnerabilityName string `json:"vulnerabilityName"`
		DateAdded         string `json:"dateAdded"`
		ShortDescription  string `json:"shortDescription"`
		RequiredAction    string `json:"requiredAction"`
	} `json:"vulnerabilities"`
}

type cfSummaryResp struct {
	Incidents []struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Status    string `json:"status"`
		Impact    string `json:"impact"`
		Shortlink string `json:"shortlink"`
		CreatedAt string `json:"created_at"`
		UpdatedAt string `json:"updated_at"`
	} `json:"incidents"`
}

func (c DigitalGridConnector) Fetch(ctx context.Context, client *http.Client) ([]model.FrequencyEvent, error) {
	now := time.Now().UTC()
	var out []model.FrequencyEvent

	// 1. CISA Known Exploited Vulnerabilities (latest 15 entries)
	if req, err := NewRequest(ctx, cisaKEVURL); err == nil {
		if resp, err := client.Do(req); err == nil {
			var cisa cisaResp
			decErr := json.NewDecoder(resp.Body).Decode(&cisa)
			resp.Body.Close()
			if decErr == nil && resp.StatusCode == http.StatusOK {
				sort.Slice(cisa.Vulnerabilities, func(i, j int) bool {
					return cisa.Vulnerabilities[i].DateAdded > cisa.Vulnerabilities[j].DateAdded
				})
				limit := min(15, len(cisa.Vulnerabilities))
				for _, v := range cisa.Vulnerabilities[:limit] {
					occ := now
					if t, err := time.Parse("2006-01-02", v.DateAdded); err == nil {
						occ = t.UTC()
					}
					out = append(out, model.FrequencyEvent{
						ID:       "urn:freq:cisa-kev:" + v.CVEID,
						FeedID:   c.Meta().ID,
						PostType: model.PostTypeOfficialBulletin,
						Topology: model.TopologyNonGeoSystemic,
						Domain:   model.DomainCyber,
						Subtype:  "CVE_EXPLOITED",
						Severity: 4,
						Title:    fmt.Sprintf("%s — %s %s", v.CVEID, v.VendorProject, v.Product),
						Summary:  truncate(v.ShortDescription, 280),
						Geometry: model.Geometry{
							RegionTags: []string{"GLOBAL", "NON_GEO"},
							PlaceName:  "Global Digital Grid",
						},
						SystemicMeta: &model.SystemicMeta{
							CVEID:         v.CVEID,
							CISAKEV:       true,
							Vendor:        v.VendorProject,
							AffectedStack: []string{strings.ToLower(v.VendorProject), strings.ToLower(v.Product)},
						},
						Sources: []model.SourceRef{{
							ProviderID:  c.Meta().ID,
							Name:        "CISA KEV Catalog",
							URL:         "https://nvd.nist.gov/vuln/detail/" + v.CVEID,
							FetchedAt:   now,
							ObservedAt:  occ,
							LicenseTier: model.LicenseOpenCommercial,
							LicenseName: "US Public Domain (CISA)",
						}},
						OccurredAt: occ,
						UpdatedAt:  now,
					})
				}
			}
		}
	}

	// 2. Cloudflare Live Status Incidents
	if req, err := NewRequest(ctx, cloudflareStatusURL); err == nil {
		if resp, err := client.Do(req); err == nil {
			var cf cfSummaryResp
			decErr := json.NewDecoder(resp.Body).Decode(&cf)
			resp.Body.Close()
			if decErr == nil && resp.StatusCode == http.StatusOK {
				for _, inc := range cf.Incidents {
					occ := now
					if t, err := time.Parse(time.RFC3339, inc.CreatedAt); err == nil {
						occ = t.UTC()
					}
					sev := 3
					if strings.EqualFold(inc.Impact, "critical") || strings.EqualFold(inc.Impact, "major") {
						sev = 5
					}
					out = append(out, model.FrequencyEvent{
						ID:       "urn:freq:cloudflare:" + inc.ID,
						FeedID:   c.Meta().ID,
						PostType: model.PostTypePressRelease,
						Topology: model.TopologyNonGeoSystemic,
						Domain:   model.DomainCyber,
						Subtype:  "CLOUD_OUTAGE",
						Severity: sev,
						Title:    "Cloudflare Incident — " + inc.Name,
						Summary:  fmt.Sprintf("Status: %s · Impact: %s", inc.Status, inc.Impact),
						Geometry: model.Geometry{
							RegionTags: []string{"GLOBAL", "NON_GEO"},
							PlaceName:  "Global Digital Grid",
						},
						SystemicMeta: &model.SystemicMeta{
							Vendor:        "Cloudflare",
							AffectedStack: []string{"cloudflare", "dns", "cdn"},
						},
						Sources: []model.SourceRef{{
							ProviderID:  c.Meta().ID,
							Name:        "Cloudflare Status",
							URL:         inc.Shortlink,
							FetchedAt:   now,
							ObservedAt:  occ,
							LicenseTier: model.LicenseOpenCommercial,
							LicenseName: "Public Status Feed",
						}},
						OccurredAt: occ,
						UpdatedAt:  now,
					})
				}
			}
		}
	}

	if len(out) == 0 {
		return nil, fmt.Errorf("digital grid returned no items")
	}
	return out, nil
}
