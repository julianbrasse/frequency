# Frequency

**Real-time situational awareness and open-source intelligence (OSINT) — live public telemetry + crowdsourced eyewitness verification, with zero engagement algorithms.**

> **Status:** Milestone 2 built (Go single binary + SQLite + 6 live DACH/Global feeds + `+ Report` eyewitness uploads with SHA-256/dHash & EXIF stripping + WebAuthn Passkeys + self-hosted PoW anti-bot + `Tune In / Tune Out`). See [`docs/V1_PLAN.md`](docs/V1_PLAN.md) and [`docs/DESIGN_SYSTEM.md`](docs/DESIGN_SYSTEM.md).

### Quick Start

```bash
go run ./cmd/frequency
# Open http://localhost:8080
```

Run tests:

```bash
go test ./...
```

---

## Core Principles

1. **Zero Engagement Ranking:** No "For You" feeds, no rage-bait optimization, no ads. Visibility is determined strictly by **proximity (GPS/Watchzone)**, **chronology**, **objective severity**, and **transparent verification state**.
2. **Evidence Over Engagement:** Every event is a "glass box" linking directly to its underlying sources—official alerts, live public webcams, transit/aviation telemetry, or eyewitness photos/videos with clear provenance labels.
3. **Feeds + Eyewitnesses Together:** Live public telemetry makes the map useful from Day 1 (with zero cold-start) and acts as objective context/corroboration for eyewitness reports; eyewitnesses fill in what official channels are too slow or vague to report.
4. **Hard Separation of Official/Sensor Data vs. Crowd Votes:** Community confirmation and flagging are always shown separately from physical/official telemetry—a crowd can flag a dispute, but can never erase sensor-backed truth or promote an uncorroborated rumor into a confirmed emergency alert.
5. **Pluggable & Open Source (`AGPL-3.0`):** Adding a new data feed is designed to be a clean, self-contained 1-file Go connector.

---

## Architecture (Planned V1)

- **Backend:** Go (minimal dependencies, `net/http` stdlib, single static binary) + SQLite (clean migration path to PostgreSQL + PostGIS) + Server-Sent Events (SSE) for real-time updates.
- **Frontend:** Mobile-first, desktop-responsive Web App (PWA) built with mostly vanilla HTML, modern CSS, and minimal TypeScript/JS—using only **MapLibre GL JS** for the map and **`hls.js`** where needed for live `.m3u8` webcam streams.
- **Identity & Anti-Bot (3 Tiers):**
  - **Read:** 100% open, no account required.
  - **Anonymous Posting:** Allowed for whistleblowers/quick tips, gated by anti-bot protection + strict rate limits, clearly labeled `Anonymous / Unverified`.
  - **Pseudonymous (Passkey):** WebAuthn Passkeys (no real name or email required), strong bot resistance, earned reputation over time.
  - **Verified (Named / Credentialed):** Vetted journalists, OSINT researchers, and official accounts.
- **Initial Coverage:** **DACH region** (Switzerland, Germany, Austria) + **Global detailed feeds** (earthquakes, severe hazards, aviation, cloud/internet outages, critical CVEs).

---

## Documentation

- [`docs/V1_PLAN.md`](docs/V1_PLAN.md) — Full V1 product plan, mobile-first UX, Go architecture, trust & anti-bot model, and phased build milestones.
- [`docs/DATA_FEEDS.md`](docs/DATA_FEEDS.md) — Verified DACH + Global data feed catalog, API quirks, and corrected license posture.

---

## License

GNU Affero General Public License v3.0 ([`LICENSE`](LICENSE)).
