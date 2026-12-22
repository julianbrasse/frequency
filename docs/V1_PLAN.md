# Frequency — V1 Plan & Architecture

> **Status:** Draft for review (before writing any application code).  
> **License:** AGPL-3.0 (always open source).  
> **Form Factor:** Mobile-first, desktop-responsive Web App (PWA). Native iOS/Android apps and enterprise/B2B dashboards come in later phases.

---

## 1. Product Goal

Frequency combines two equally important pillars into one calm, factual utility:

1. **Live Public Telemetry (Day-1 Utility & Corroboration):** Official civil alerts, transit disruptions, river/flood gauges, weather/earthquakes, live public webcams, aviation telemetry, and critical digital/cyber outages.
2. **Community & Eyewitness Reporting (Ground Truth):** Fast mobile photo/video/note submissions from people on the ground, clearly labeled by provenance and corroborated by nearby witnesses and live feeds.

**Starting Geography:** **DACH** (Switzerland, Germany, Austria) for deep local coverage + **Global** layer for high-impact physical and digital events (major earthquakes/disasters, aviation anomalies, cloud/BGP outages, critical/actively exploited CVEs).

---

## 2. Mobile-First & Desktop-Responsive UX

Rather than cramming a desktop cockpit onto a phone, the UI is designed **mobile-first** and expands naturally on desktop.

### Core Surfaces
1. **Radar (Map — Primary View)**
   - Full-bleed dark vector map (MapLibre GL JS), no cramped sidebars covering the map.
   - **Range Dial:** `500m · 2km · 5km · 15km · 50km · Global`.
   - **Layer Toggles:** `All`, `Alerts & Hazards`, `Transit`, `Weather & Floods`, `Webcams`, `Aviation`, `Eyewitnesses`.
   - **Tap a pin:** Mobile opens a draggable bottom sheet; desktop opens a clean side drawer showing live proof (official bulletin, webcam still/HLS stream, telemetry, or eyewitness media).
2. **Feed (Chronological Stream + Global/Digital)**
   - **Local Tab:** Zero-algorithm chronological list of events inside your Range Dial (or pinned Watchzones), with multi-source events grouped cleanly.
   - **Global / Digital Tab:** High-severity global physical events (Severity ≥ 4) + non-geographic systemic events (major cloud outages, BGP blackouts, actively exploited / critical CVEs) so they never clutter the local map.
3. **Report (`+` Action — Fast Field & Tip Submission)**
   - Snap a photo/short clip directly from the phone camera or attach primary evidence (dashcam/doorbell clip, document/PDF—explicitly tagged as `External Upload`).
   - Auto-fill GPS + timestamp, with the ability to adjust the event pin on the map or mark the report as **Region-wide / Non-geographic** (e.g., policy decisions, outages, CVEs).
   - **3 Post Types** (to support civic/investigative reporting without turning into opinion-driven social media):
     - **Live Incident:** `Hazard & Emergency`, `Weather & Flood`, `Transit & Roads`, `Infrastructure & Outages`, `Cyber & Digital`, `Civic & Assemblies`.
     - **Official Bulletin:** Direct structured notices from verified governments, municipalities, or public agencies.
     - **Investigative Brief / Tip:** Evidence-backed reports from freelance journalists or whistleblowers (primary docs, records, media). Text-only tips without primary evidence remain strictly in the `Unverified` raw tier.
   - Submit with anti-bot check.
4. **Watchzones & Preferences**
   - Save regions/places you care about (e.g., Home, Zurich HB, Parents' town) and customize which lenses/channels are active.

### Visual Guardrails
- Restrained dark tactical palette (deep charcoal/obsidian surfaces, crisp `1px` borders, `tabular-nums` for telemetry).
- Semantic-only accent colors:
  - Green: Official / Sensor-backed
  - Cyan: Verified Analyst / Credentialed
  - Amber: Unverified Eyewitness / Contested
  - Red: Critical Hazard / Debunked

---

## 3. Identity, Anti-Bot & Simple Trust Model (V1)

We deliberately avoid over-engineering a 25-parameter Bayesian math engine before having real users. Instead, V1 uses **strict, transparent, auditable rules** that can evolve cleanly as traffic grows.

### 3.1 Three Posting Identity Tiers (Reading Is Always Public)
| Tier | How It Works | Anti-Bot Defense | Badge & Default Trust |
| :--- | :--- | :--- | :--- |
| **1. Anonymous** | No account required (protects whistleblowers & quick tips). | Invisible anti-bot challenge (e.g., Cloudflare Turnstile or self-hosted ALTCHA PoW) + strict per-IP/session rate limits. | `Anonymous · Unverified`. Visible in raw feed; cannot trigger automated alerts alone. |
| **2. Pseudonymous (Passkey)** | Random/chosen handle bound to a WebAuthn Passkey (`go-webauthn`). No real name, email, or phone required. | Hardware/platform Passkey (`UV=true`) + account age ramp + rate limiting. | `Pseudonymous`. Can post, confirm ("I see this too"), mark resolved, or flag; earns transparent accuracy history over time. |
| **3. Verified (Named / Credentialed)** | Manually vetted journalists, OSINT researchers, domain experts, or official organizations (linked to Passkey). | Vetted credentials + Passkey + public audit log of every verification/debunk action. | `Verified · [Name/Role]`. Can attach verification notes, merge duplicate reports, and publish factual Dossiers (V2). |

### 3.2 Hard Separation of Evidence (Anti-Brigading Invariant)
Every event displays **two separate, non-overlapping signals**—never mashed into one single gameable score:
1. **Evidence / Provenance Tier:**
   - `OFFICIAL_TELEMETRY` — Direct physical sensor or official agency bulletin (e.g., USGS, Alertswiss, NINA, SBB, BAFU, CISA KEV).
   - `CORROBORATED` — Confirmed by multiple independent sources (e.g., official feed + eyewitness, or ≥ 2 independent eyewitnesses / verified analyst).
   - `UNVERIFIED_REPORT` — Single eyewitness or anonymous submission.
   - `CONTESTED` — Significant conflicting reports or active dispute flag.
2. **Community Signals (Shown Alongside, Never Erasing Sensors):**
   - `Confirm ("Still happening / I see this")`
   - `Resolved ("Cleared / Over")`
   - `Flag ("Duplicate / Old footage / Wrong location / Synthetic")`
   - **Critical rule:** Flags and forensic vetoes (e.g., recycled image hash match) apply to the **individual media item or report**, *never* silently deleting or debunking an entire official/sensor-backed event.

### 3.3 Practical Media Forensics & Privacy (V1)
- Compute **SHA-256** and **perceptual hash (dHash)** on uploaded images to detect exact duplicates and recycled old media.
- Extract **EXIF/container metadata** (capture timestamp, GPS if present, camera/encoder hints) and show transparently whether it matches the claimed location/time—without punishing delayed dashcam/CCTV uploads.
- **Privacy (EU GDPR / Swiss FADP):** Preserve original cryptographic hash; provide a clear privacy/takedown reporting path and optional client-side blur tool during upload (automated server-side face/plate blurring can be added as volume grows).
- **No life-safety liability overreach:** Frequency displays verified telemetry and eyewitness facts—it does **not** issue fabricated evacuation routes or unverified predictive "move 50m uphill in 18 minutes" commands.

---

## 4. Technical Architecture (Go + Mostly Vanilla Web)

Designed for **minimal moving parts**, **high security**, **single-binary deployment**, and **easy open-source contributions**.

### 4.1 Stack
- **Backend:** Go (`1.23+`), primarily standard library (`net/http`, `encoding/json`, `encoding/xml`, `context`, `sync`).
  - Only essential, battle-tested dependencies:
    - SQLite driver (`modernc.org/sqlite` or `mattn/go-sqlite3`) — clean repository interface so PostgreSQL + PostGIS is a drop-in upgrade later.
    - WebAuthn Passkeys (`github.com/go-webauthn/webauthn`).
    - Lightweight EXIF/image helpers.
- **Real-Time Delivery:** Server-Sent Events (`GET /api/stream`) — native browser `EventSource`, zero WebSocket complexity, automatic reconnect.
- **Frontend:** Vanilla HTML5 + Modern CSS + minimal TypeScript/JS (bundled cleanly or served directly via `go:embed` from the single binary).
  - External JS libs strictly limited to **MapLibre GL JS** (map) and **`hls.js`** (live `.m3u8` webcams on non-Safari browsers).
- **Media Storage:** Local disk in dev / S3-compatible object storage (e.g., Cloudflare R2 / MinIO / Hetzner Object Storage) in production.

### 4.2 Pluggable 1-File Feed Connector System
Making it dead-simple to add new feeds is a core architectural requirement:

```go
type ConnectorMeta struct {
    ID           string        // e.g. "ch-alertswiss"
    Name         string        // e.g. "Alertswiss Polyalert"
    Domain       Domain        // HAZARD, HYDRO, TRANSIT, WEATHER, AVIATION, CYBER, WEBCAM, CIVIC
    Regions      []string      // e.g. ["CH", "DACH"] or ["GLOBAL"]
    PollInterval time.Duration // e.g. 2 * time.Minute
    LicenseTier  LicenseTier   // OPEN_COMMERCIAL, SHARE_ALIKE, ATTRIBUTION, NON_COMMERCIAL
    LicenseName  string        // e.g. "BAFU OGD", "DL-DE-BY-2.0", "ODbL-1.0"
    SourceURL    string
}

type FeedConnector interface {
    Meta() ConnectorMeta
    Fetch(ctx context.Context, client *http.Client) ([]FrequencyEvent, error)
}
```

- **How adding a feed works:** Drop a single `.go` file in `internal/feeds/`, implement `Meta()` and `Fetch()`, and register it in `internal/feeds/registry.go`.
- **Automatic platform guarantees:** The central scheduler automatically handles singleflight polling, timeouts, exponential backoff circuit breakers, `stale_since` health badges (never silently faking "all clear" when a feed is down), attribution display, and license filtering.

### 4.3 Universal Event Schema (`FrequencyEvent`)
One normalized JSON/SQL model represents every item on the platform:
- `id` (deterministic URN, e.g. `urn:freq:alertswiss:...` or `urn:freq:report:...`)
- `post_type`: `LIVE_INCIDENT` | `OFFICIAL_BULLETIN` | `PRESS_RELEASE` | `INVESTIGATIVE_BRIEF`
- `topology`: `GEO_POINT` | `GEO_POLYGON` | `GEO_CORRIDOR` | `NON_GEO_SYSTEMIC`
- `domain`: `HAZARD` | `HYDRO` | `WEATHER` | `TRANSIT` | `AVIATION` | `WEBCAM` | `CYBER` | `CIVIC` | `INVESTIGATION`
- `severity`: `1..5`
- `title`, `summary`, `occurred_at`, `updated_at`, `expires_at`
- `geometry`: `lat`, `lon`, optional `geojson`, `region_tags` (`["CH", "DACH"]`, `["GLOBAL"]`), optional `corridor_ref`
- `provenance`: `source_tier` (`OFFICIAL_TELEMETRY`, `CORROBORATED`, `UNVERIFIED_REPORT`, `CONTESTED`), `author_tier` (`SYSTEM`, `ANONYMOUS`, `PSEUDONYMOUS`, `VERIFIED`), `sources[]`, `license_meta`
- `media[]`: `kind` (`IMAGE`, `MP4`, `HLS_M3U8`, `DOCUMENT`), `url`/`proxy_url`, `sha256`, `dhash`, `exif_summary`, `capture_mode` (`IN_APP` vs `EXTERNAL_UPLOAD`)
- `community`: `confirm_count`, `resolved_count`, `flag_count` (kept strictly separate from official provenance)
- `systemic_meta` (optional, for cyber/CVEs/outages): `cve_id`, `cvss`, `epss`, `cisa_kev`, `affected_stack[]`

### 4.4 Planned Repo Layout
```text
frequency/
├── cmd/frequency/          # Entrypoint (single binary serving API + embedded web UI)
├── internal/
│   ├── model/              # FrequencyEvent, User, Report, Connector types
│   ├── store/              # SQLite persistence + migrations (Postgres-ready interface)
│   ├── feeds/              # Pluggable 1-file feed connectors + scheduler + circuit breaker
│   ├── auth/               # WebAuthn Passkeys + sessions + rate limiting + anti-bot
│   ├── media/              # Upload validation, SHA-256/dHash, EXIF, SSRF-safe media proxy
│   └── api/                # REST endpoints + SSE live stream
├── web/                    # Mobile-first responsive vanilla HTML/CSS/TS + MapLibre GL
├── docs/                   # Planning, feed catalog, contributor guide
├── LICENSE                 # AGPL-3.0
└── README.md
```

---

## 5. Phased Build Roadmap

Each milestone is small, runnable, and pushed to GitHub before moving to the next:

- **Milestone 1 — Core Skeleton & First 6 Live Feeds (DACH + Global)**
  - Go server + SQLite + `FeedConnector` scheduler + Feed Health endpoint.
  - First 6 rock-solid connectors: Alertswiss (CH), Existenz/BAFU Hydro (CH), Swiss Transit (`transport.opendata.ch`), Germany NINA/MOWAS (DE), USGS Earthquakes (Global), CISA KEV + Cloud Status (Global Digital).
  - Mobile-first MapLibre GL Radar + chronological Feed + Global/Digital tab + Event detail bottom sheet/drawer.
- **Milestone 2 — Eyewitness Reporting, Media & 3-Tier Identity**
  - Fast `+ Report` flow (photo/short video upload, GPS pin, category, note).
  - Anonymous (anti-bot + rate limit), Pseudonymous (WebAuthn Passkeys), and Verified (admin-vetted badge) tiers.
  - Confirm / Resolved / Flag actions + SHA-256/dHash duplicate check + EXIF summary + basic moderation tools.
- **Milestone 3 — Expanded DACH + Global Feeds & Live Webcams**
  - Add Austria feeds (GeoSphere Austria / flood/warning feeds), Germany Autobahn warnings, EMSC quakes, GDACS, MET Norway, `adsb.lol` aviation, CIRCL EUVD / EPSS CVEs, IODA outages, and SSRF-safe live webcam viewing (TfL JamCams, Norway Vegvesen HLS, Fintraffic, etc.).
  - Simple event grouping (corridor + proximity + CVE alias dedup) and saved Watchzones.
- **Milestone 4 — Hardening & Public Launch Prep**
  - Docker Compose + deployment guide (e.g., single VPS + S3 media storage), contributor guide (`CONTRIBUTING.md` with "Add a Feed in 10 Minutes" template), security review (CSP, SSRF, upload limits, rate limits).

### V2 Roadmap (Trust, Publishing & Native Mobile)
- **Uneditable Proximity Badges:** Separate `Event Location` (editable pin) from `Capture Proof` (`On-Scene Proximity Verified` within ~1–2 km vs. `Remote / Unverified Location`, without storing/exposing exact uploader GPS).
- **Verified Official Government & Agency Publishing:** Self-serve domain verification (DNS TXT on `.admin.ch` / `.gov` / `.gouv.fr` + vetting) so municipalities, transit agencies, and civil protection offices can publish structured `OFFICIAL_BULLETIN` posts natively.
- **Freelance Journalist Investigative Briefs:** Structured long-form factual Dossiers linking multiple live events, timelines, and primary documents (PDFs, public records, geolocated media) with public audit trails.
- **Whistleblower Safe Mode (Security-Audited):** Zero-IP-log anonymous intake, automated stripping of uploader-identifying EXIF/PDF metadata, and clear Tor/VPN OPSEC guidance.
- **Native iOS & Android Apps:** `RawCapture` in-app camera with hardware C2PA signing, Apple App Attest / Android Play Integrity, and true background geofenced push alerts.

### V3 Roadmap (OSINT Workbench & Planetary Resilience)
- **Desktop OSINT Analyst Studio:** Multi-pane forensic workbench (SunCalc shadow/ephemeris checks, cross-bearing triangulation, multi-cam timeline sync, calibrated trust/reputation analytics).
- **Offline Disaster Mesh:** Peer-to-peer BLE / Wi-Fi Direct relay for severed-grid emergencies.
- **Enterprise / NGO / Newsroom API:** Commercial B2B firehose and team workspaces (strictly isolating `NON_COMMERCIAL` feeds) to sustainably fund the open-source project.

