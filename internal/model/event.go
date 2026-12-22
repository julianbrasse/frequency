package model

import "time"

// PostType separates real-time field events from official agency bulletins,
// company/NGO press releases (Medienmitteilungen), and investigative briefs.
type PostType string

const (
	PostTypeLiveIncident       PostType = "LIVE_INCIDENT"
	PostTypeOfficialBulletin   PostType = "OFFICIAL_BULLETIN"
	PostTypePressRelease       PostType = "PRESS_RELEASE"
	PostTypeInvestigativeBrief PostType = "INVESTIGATIVE_BRIEF"
)

// Topology describes how an event maps onto geography (or borderless digital infrastructure).
type Topology string

const (
	TopologyGeoPoint        Topology = "GEO_POINT"
	TopologyGeoPolygon      Topology = "GEO_POLYGON"
	TopologyGeoCorridor     Topology = "GEO_CORRIDOR"
	TopologyNonGeoSystemic  Topology = "NON_GEO_SYSTEMIC"
)

// Domain is the operational category of an event.
type Domain string

const (
	DomainHazard        Domain = "HAZARD"
	DomainHydro         Domain = "HYDRO"
	DomainWeather       Domain = "WEATHER"
	DomainTransit       Domain = "TRANSIT"
	DomainAviation      Domain = "AVIATION"
	DomainWebcam        Domain = "WEBCAM"
	DomainCyber         Domain = "CYBER"
	DomainCivic         Domain = "CIVIC"
	DomainInvestigation Domain = "INVESTIGATION"
)

// SourceTier indicates objective provenance, strictly separate from crowd votes.
type SourceTier string

const (
	SourceTierOfficialTelemetry SourceTier = "OFFICIAL_TELEMETRY"
	SourceTierCorroborated      SourceTier = "CORROBORATED"
	SourceTierUnverifiedReport  SourceTier = "UNVERIFIED_REPORT"
	SourceTierContested         SourceTier = "CONTESTED"
)

// AuthorTier indicates the identity verification level of the submitter.
type AuthorTier string

const (
	AuthorTierSystem       AuthorTier = "SYSTEM"
	AuthorTierAnonymous    AuthorTier = "ANONYMOUS"
	AuthorTierPseudonymous AuthorTier = "PSEUDONYMOUS"
	AuthorTierVerified     AuthorTier = "VERIFIED"
)

// LicenseTier classifies upstream feed redistribution rights.
type LicenseTier string

const (
	LicenseOpenCommercial   LicenseTier = "OPEN_COMMERCIAL"
	LicenseShareAlike       LicenseTier = "SHARE_ALIKE"
	LicenseAttributionOrKey LicenseTier = "ATTRIBUTION_OR_KEY"
	LicenseNonCommercial    LicenseTier = "NON_COMMERCIAL"
)

// Geometry holds spatial coordinates and regional tags.
// Lat and Lon are pointers so missing coordinates are explicit (never silently 0,0).
type Geometry struct {
	Lat         *float64 `json:"lat,omitempty"`
	Lon         *float64 `json:"lon,omitempty"`
	RegionTags  []string `json:"region_tags"`
	CorridorRef string   `json:"corridor_ref,omitempty"`
	PlaceName   string   `json:"place_name,omitempty"`
}

// SourceRef links an event back to its raw upstream proof ("glass box").
type SourceRef struct {
	ProviderID  string    `json:"provider_id"`
	Name        string    `json:"name"`
	URL         string    `json:"url"`
	FetchedAt   time.Time `json:"fetched_at"`
	ObservedAt  time.Time `json:"observed_at"`
	LicenseTier LicenseTier `json:"license_tier"`
	LicenseName string    `json:"license_name"`
}

// SystemicMeta carries optional structured fields for borderless cyber/outage events.
type SystemicMeta struct {
	CVEID         string   `json:"cve_id,omitempty"`
	CVSS          float64  `json:"cvss,omitempty"`
	CISAKEV       bool     `json:"cisa_kev,omitempty"`
	Vendor        string   `json:"vendor,omitempty"`
	AffectedStack []string `json:"affected_stack,omitempty"`
}

// CommunitySignals tracks crowd confirmations/flags separately from official provenance.
type CommunitySignals struct {
	ConfirmCount  int `json:"confirm_count"`
	ResolvedCount int `json:"resolved_count"`
	FlagCount     int `json:"flag_count"`
}

// MediaAttachment represents an uploaded photo, video, or primary document.
type MediaAttachment struct {
	ID              string `json:"id"`
	Kind            string `json:"kind"` // "IMAGE" | "DOCUMENT"
	URL             string `json:"url"`
	MimeType        string `json:"mime_type"`
	OriginalSHA256  string `json:"original_sha256"`
	DHash           string `json:"dhash,omitempty"`
	DuplicateOfID   string `json:"duplicate_of_id,omitempty"`
	MetadataStrip   bool   `json:"metadata_stripped"`
	CaptureMode     string `json:"capture_mode"` // "IN_APP" | "EXTERNAL_UPLOAD"
}

// User represents a pseudonymous Passkey or Verified account (no email/phone required).
type User struct {
	ID            string     `json:"id"`
	Handle        string     `json:"handle"`
	AuthorTier    AuthorTier `json:"author_tier"` // PSEUDONYMOUS | VERIFIED
	VerifiedLabel string     `json:"verified_label,omitempty"`
	CreatedAt     time.Time  `json:"created_at"`
}

// FrequencyEvent is the canonical, universal record for all local and global items.
type FrequencyEvent struct {
	ID           string            `json:"id"`
	FeedID       string            `json:"feed_id"`
	PostType     PostType          `json:"post_type"`
	Topology     Topology          `json:"topology"`
	Domain       Domain            `json:"domain"`
	Subtype      string            `json:"subtype"`
	Severity     int               `json:"severity"` // 1 (Info) .. 5 (Critical)
	Title        string            `json:"title"`
	Summary      string            `json:"summary"`
	Geometry     Geometry          `json:"geometry"`
	SourceTier   SourceTier        `json:"source_tier"`
	AuthorTier   AuthorTier        `json:"author_tier"`
	AuthorHandle string            `json:"author_handle,omitempty"`
	Sources      []SourceRef       `json:"sources"`
	Media        []MediaAttachment `json:"media,omitempty"`
	SystemicMeta *SystemicMeta     `json:"systemic_meta,omitempty"`
	Community    CommunitySignals  `json:"community"`
	RawMetrics   map[string]any    `json:"raw_metrics,omitempty"`
	IsNominal    bool              `json:"is_nominal,omitempty"`
	OccurredAt   time.Time         `json:"occurred_at"`
	UpdatedAt    time.Time         `json:"updated_at"`
}

// FeedHealth reports live operational status and licensing metadata for each connector.
type FeedHealth struct {
	FeedID       string      `json:"feed_id"`
	Name         string      `json:"name"`
	Domain       Domain      `json:"domain"`
	Regions      []string    `json:"regions"`
	LicenseTier  LicenseTier `json:"license_tier"`
	LicenseName  string      `json:"license_name"`
	SourceURL    string      `json:"source_url"`
	Status       string      `json:"status"` // "pending", "ok", "degraded", "circuit_open"
	LastSuccess  *time.Time  `json:"last_success,omitempty"`
	LastAttempt  *time.Time  `json:"last_attempt,omitempty"`
	StaleSince   *time.Time  `json:"stale_since,omitempty"`
	LastError    string      `json:"last_error,omitempty"`
	Failures     int         `json:"failures"`
	EventCount   int         `json:"event_count"`
	LatencyMS    int64       `json:"latency_ms"`
}
