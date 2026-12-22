# Frequency — UI & UX Design System (`freq-ui`)

> **Goal:** One cohesive, calm, minimalist visual language across Radar, Stream, Static, Report, Digital Grid, and Watchzones—built with **as little CSS as possible** by styling a small set of reusable primitives rather than writing one-off rules per screen.

---

## 1. Core UX Principles

1. **Calm Instrument, Not Noisy Cockpit:** Every control must earn its pixels. If a control is used once per session (like choosing a Hub or Range), put it inside a popover—never permanently bolted onto the header.
2. **Header Budget — Max 3 Items:**
   - **Left:** `Frequency` mark + **one combined Scope Pill** (`Zürich · 25 km ▾`) that opens a popover for Hub, Range Dial, and Watchzones.
   - **Center / Right:** Compact **Search** trigger/input.
   - **Far Right:** **Identity / Account** button (`Anonymous` / `Passkey` / `Verified`), with a subtle status dot if any upstream feed is degraded.
3. **The 3 Core Radio Views + 1 Primary Action:**
   - **Stream** — Synthesized, verified & corroborated events: clustered live incidents, Official Bulletins, Press Releases (*Medienmitteilungen*), and Investigative Briefs. *(Nominal "everything is fine" sensor heartbeats never spam the Stream—they live as quiet nodes on Radar.)*
   - **Radar** — Full-bleed dark spatial map with minimal floating layer controls. Tapping any pin opens the **exact same** Event Sheet used in Stream and Static.
   - **Static** — Raw, zero-algorithm chronological firehose where unverified eyewitness tips, anonymous reports, and raw observations land first.
   - **`+ Report`** — Primary action (center button on mobile nav, top CTA on desktop rail) for fast field capture, tips, or verified official/press publishing.
   - **Global / Digital** — Borderless systemic events (cloud outages, BGP blackouts, actively exploited CVEs, major global disasters) accessible cleanly without polluting local neighborhoods.
4. **Navigation Symmetry (Mobile ↔ Desktop):**
   - **Mobile (`< 900px`):** Fixed bottom navigation bar (`Stream`, `Radar`, `+ Report`, `Static`, `More/Digital`). Detail views open as bottom sheets.
   - **Desktop (`>= 900px`):** Slim `64px` left icon-rail with the exact same destinations. Detail views open as right-hand slide-over drawers.
5. **Glass-Box Transparency Everywhere:** Official/sensor provenance is always visually distinct from community `Tune In / Tune Out` (Confirm / Flag) signals.

---

## 2. Minimal CSS Architecture (~250 Lines Total)

Instead of writing custom CSS for every feature, Frequency uses **two tiny stylesheets**:
1. **`tokens.css`** — Color, spacing, typography, radius, and z-index variables.
2. **`ui.css`** — **10 reusable primitives** that compose every screen in the app.

### 2.1 Design Tokens
- **Surfaces (Obsidian / Charcoal — zero purple, zero neon glows, zero grid backgrounds):**
  - `--bg-0`: `hsl(220, 26%, 6%)` (app canvas)
  - `--bg-1`: `hsl(220, 22%, 10%)` (primary surfaces, nav, sheets)
  - `--bg-2`: `hsl(220, 20%, 14%)` (cards, inputs, interactive pills)
  - `--bg-3`: `hsl(220, 18%, 18%)` (hover states)
  - `--line-1`: `hsl(220, 18%, 18%)` (`1px` structural hairline)
  - `--line-2`: `hsl(220, 16%, 28%)` (interactive hover/focus border)
- **Typography:**
  - `--font-sans`: `Inter`, system sans-serif (UI & prose)
  - `--font-mono`: `JetBrains Mono`, monospace with `font-variant-numeric: tabular-nums` (timestamps, coordinates, metrics, badges)
- **Spacing Scale (strict 4px grid):** `--sp-1: 4px`, `--sp-2: 8px`, `--sp-3: 12px`, `--sp-4: 16px`, `--sp-6: 24px`.
- **Semantic Accents (Meaning Only — Never Decorative):**
  - `--ok`: `#22c55e` (Official Telemetry / Verified Sensor / Nominal)
  - `--info`: `#38bdf8` (Press Release / Verified Analyst / Active Selection)
  - `--warn`: `#f59e0b` (Unverified Static Report / Moderate Caution / Contested)
  - `--crit`: `#ef4444` (Severe & Critical Hazard / Debunked)

### 2.2 The 10 Reusable Primitives

| Primitive | CSS Class | Purpose & Reuse Rule |
| :--- | :--- | :--- |
| **1. Layout Stack / Row** | `.f-stack`, `.f-row` | Replaces ad-hoc flex layouts everywhere; controlled via `--gap` (`--sp-2`, `--sp-3`, `--sp-4`). |
| **2. Surface** | `.f-surface` | Unified container styling (background, `1px` hairline, border-radius, padding) used by cards, popovers, dialogs, and metric boxes. |
| **3. Button** | `.f-btn` + `--primary` / `--ghost` / `--danger` | Exactly 3 variants across the entire app (consistent height `34px`, focus ring, hover). |
| **4. Chip** | `.f-chip` + `.is-active` | Toggleable filter pills for domains, lenses, and post types. |
| **5. Badge** | `.f-badge` + `--ok` / `--info` / `--warn` / `--crit` | Monospaced semantic pill for Post Type (`OFFICIAL`, `PRESS`, `BRIEF`, `LIVE`, `STATIC`), Severity, and Provenance. |
| **6. Form Field** | `.f-field` | Single rule styling `<input>`, `<select>`, and `<textarea>` consistently. |
| **7. Event Card** | `.f-card` | **One** universal card component used in Stream, Static, Global/Digital, and Watchzones. Adapts cleanly by `post_type` and `source_tier` via badges, not custom layouts. |
| **8. Detail Sheet** | `.f-sheet` | Unified overlay: slide-up bottom sheet on mobile, right-hand `440px` drawer on desktop. Used for Event Details, Scope Picker, and Report Composer. |
| **9. Meta Key-Value** | `.f-kv` | Compact telemetry / metadata cell (coordinates, UTC time, river flow, CVE ID) used inside Detail Sheets and Feed Health rows. |
| **10. Empty / Status Banner** | `.f-notice` | Consistent feedback for empty radius, degraded feeds (`stale_since`), or unverified Static warnings. |

---

## 3. Rules to Prevent CSS & UX Bloat

1. **No page-specific CSS unless unavoidable:** Before adding a new class, ask if `.f-surface`, `.f-stack`, `.f-row`, `.f-badge`, or `.f-kv` already solves it.
2. **Never nest cards more than 1 level deep:** A `.f-card` contains text, badges, and optional media—never nested rounded cards inside cards.
3. **One source of truth for Post Types:**
   - `LIVE_INCIDENT` → `LIVE` (neutral / severity-colored)
   - `OFFICIAL_BULLETIN` → `OFFICIAL` (`--ok` green)
   - `PRESS_RELEASE` → `PRESS RELEASE` (`--info` cyan)
   - `INVESTIGATIVE_BRIEF` → `BRIEF` (`--info` cyan)
   - Unverified Static submission → `UNVERIFIED` (`--warn` amber)
4. **Separate quiet heartbeats from breaking signals:** Nominal status checks (e.g., "Zürich HB normal", "Limmat normal") belong on **Radar** as subtle Live Nodes or in a collapsed status strip—never flooding **Stream** ahead of real events.
