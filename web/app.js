const HUBS = {
  zurich: { label: "Zürich", lat: 47.3769, lon: 8.5417, zoom: 8.8 },
  bern:   { label: "Bern",   lat: 46.9480, lon: 7.4474, zoom: 8.8 },
  berlin: { label: "Berlin", lat: 52.5200, lon: 13.4050, zoom: 6.8 },
  dach:   { label: "DACH",   lat: 47.9000, lon: 9.8000, zoom: 5.7 },
  global: { label: "Global", lat: 25.0000, lon: 10.0000, zoom: 1.6 },
};

const VIEW_META = {
  stream: { title: "Stream", sub: "Verified telemetry, official bulletins, press releases & corroborated threads." },
  static: { title: "Static", sub: "Unfiltered chronological firehose — unverified eyewitness tips & raw observations." },
};

const state = {
  view: "stream",
  hub: "zurich",
  rangeKM: 250,
  domain: "ALL",
  search: "",
  events: [],
  radarEvents: [],
  feeds: [],
  user: null,
  activeEvent: null,
};

let map = null;
let markers = [];

// DOM refs
const scopeTrigger = document.getElementById("scope-trigger");
const scopeLabel = document.getElementById("scope-label");
const scopePopover = document.getElementById("scope-popover");
const hubSelect = document.getElementById("hub-select");
const searchInput = document.getElementById("search-input");
const liveDot = document.getElementById("live-dot");
const sourcesCount = document.getElementById("sources-count");
const authLabel = document.getElementById("auth-label");
const stageFeed = document.getElementById("stage-feed");
const stageRadar = document.getElementById("stage-radar");
const viewHeading = document.getElementById("view-heading");
const viewSubtitle = document.getElementById("view-subtitle");
const viewNotice = document.getElementById("view-notice");
const baselineStrip = document.getElementById("baseline-strip");
const feedList = document.getElementById("feed-list");
const detailBackdrop = document.getElementById("detail-backdrop");
const detailSheet = document.getElementById("detail-sheet");
const reportSheet = document.getElementById("report-sheet");
const sourcesDialog = document.getElementById("sources-dialog");
const authDialog = document.getElementById("auth-dialog");

const esc = (s) => String(s ?? "").replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");
const sevColor = (s) => (s >= 5 ? "#ef4444" : s === 4 ? "#f97316" : s === 3 ? "#f59e0b" : s === 2 ? "#38bdf8" : "#22c55e");

function ptLabel(pt) {
  switch (pt) {
    case "OFFICIAL_BULLETIN": return "OFFICIAL";
    case "PRESS_RELEASE": return "PRESS RELEASE";
    case "INVESTIGATIVE_BRIEF": return "BRIEF";
    default: return "LIVE";
  }
}

function relTime(iso) {
  const sec = Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 1000));
  if (sec < 60) return `${sec}s ago`;
  if (sec < 3600) return `${Math.floor(sec / 60)}m ago`;
  if (sec < 86400) return `${Math.floor(sec / 3600)}h ago`;
  const days = Math.floor(sec / 86400);
  return days > 30 ? `${Math.floor(days / 30)}mo ago` : `${days}d ago`;
}

const isOngoing = (iso) => Date.now() - new Date(iso).getTime() > 7 * 86400 * 1000;

function updateScopeLabel() {
  const h = HUBS[state.hub];
  const r = state.rangeKM === 0 || state.hub === "global" ? "Global" : `${state.rangeKM} km`;
  scopeLabel.textContent = `${h.label} · ${r}`;
}

// --- Self-Hosted SHA-256 Proof-of-Work Solver (WebCrypto) ---
async function solvePoW() {
  const res = await fetch("/api/challenge");
  const ch = await res.json();
  const enc = new TextEncoder();
  for (let nonce = 0; nonce < 500000; nonce++) {
    const buf = await crypto.subtle.digest("SHA-256", enc.encode(`${ch.salt}:${nonce}`));
    const bytes = new Uint8Array(buf);
    if (leadingZeroBits(bytes) >= ch.difficulty) {
      return { salt: ch.salt, nonce: String(nonce), signature: ch.signature, expires_at: ch.expires_at };
    }
  }
  throw new Error("failed to solve anti-bot challenge");
}

function leadingZeroBits(bytes) {
  let total = 0;
  for (const b of bytes) {
    if (b === 0) { total += 8; continue; }
    total += Math.clz32(b) - 24;
    break;
  }
  return total;
}

// --- Base64URL helpers for WebAuthn Passkeys ---
function b64urlToBuf(s) {
  const pad = "=".repeat((4 - (s.length % 4)) % 4);
  const bin = atob(s.replaceAll("-", "+").replaceAll("_", "/") + pad);
  return Uint8Array.from(bin, (c) => c.charCodeAt(0));
}
function bufToB64url(buf) {
  const bytes = new Uint8Array(buf);
  let bin = "";
  for (const b of bytes) bin += String.fromCharCode(b);
  return btoa(bin).replaceAll("+", "-").replaceAll("/", "_").replaceAll("=", "");
}

async function refreshAuth() {
  try {
    const res = await fetch("/api/auth/me");
    const data = await res.json();
    state.user = data.authenticated ? data.user : null;
  } catch {
    state.user = null;
  }
  const loggedOut = document.getElementById("auth-logged-out");
  const loggedIn = document.getElementById("auth-logged-in");
  const repId = document.getElementById("report-identity");
  if (state.user) {
    authLabel.textContent = state.user.handle;
    loggedOut.classList.add("hidden");
    loggedIn.classList.remove("hidden");
    document.getElementById("auth-current-user").textContent = `${state.user.handle} (${state.user.author_tier})`;
    repId.textContent = `${state.user.handle} (${state.user.author_tier})`;
  } else {
    authLabel.textContent = "Anonymous";
    loggedIn.classList.add("hidden");
    loggedOut.classList.remove("hidden");
    repId.textContent = "Anonymous (PoW anti-bot)";
  }
}

async function registerPasskey() {
  const handle = document.getElementById("auth-handle").value.trim();
  const msg = document.getElementById("auth-msg");
  msg.textContent = "Starting Passkey ceremony...";
  try {
    const r1 = await fetch("/api/auth/register/begin", {
      method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ handle }),
    });
    const d1 = await r1.json();
    if (!r1.ok) throw new Error(d1.error || "registration failed");

    const pub = d1.options.publicKey;
    pub.challenge = b64urlToBuf(pub.challenge);
    pub.user.id = b64urlToBuf(pub.user.id);
    if (pub.excludeCredentials) {
      pub.excludeCredentials = pub.excludeCredentials.map((c) => ({ ...c, id: b64urlToBuf(c.id) }));
    }

    const cred = await navigator.credentials.create({ publicKey: pub });
    const payload = {
      id: cred.id,
      rawId: bufToB64url(cred.rawId),
      type: cred.type,
      response: {
        attestationObject: bufToB64url(cred.response.attestationObject),
        clientDataJSON: bufToB64url(cred.response.clientDataJSON),
      },
    };
    const r2 = await fetch(`/api/auth/register/finish?token=${encodeURIComponent(d1.token)}`, {
      method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload),
    });
    const d2 = await r2.json();
    if (!r2.ok) throw new Error(d2.error || "verification failed");

    msg.textContent = "Passkey registered!";
    await refreshAuth();
  } catch (err) {
    msg.textContent = err.message;
  }
}

async function loginPasskey() {
  const handle = document.getElementById("auth-handle").value.trim();
  const msg = document.getElementById("auth-msg");
  msg.textContent = "Waiting for Passkey...";
  try {
    const r1 = await fetch("/api/auth/login/begin", {
      method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ handle }),
    });
    const d1 = await r1.json();
    if (!r1.ok) throw new Error(d1.error || "login failed");

    const pub = d1.options.publicKey;
    pub.challenge = b64urlToBuf(pub.challenge);
    if (pub.allowCredentials) {
      pub.allowCredentials = pub.allowCredentials.map((c) => ({ ...c, id: b64urlToBuf(c.id) }));
    }

    const cred = await navigator.credentials.get({ publicKey: pub });
    const payload = {
      id: cred.id,
      rawId: bufToB64url(cred.rawId),
      type: cred.type,
      response: {
        authenticatorData: bufToB64url(cred.response.authenticatorData),
        clientDataJSON: bufToB64url(cred.response.clientDataJSON),
        signature: bufToB64url(cred.response.signature),
        userHandle: cred.response.userHandle ? bufToB64url(cred.response.userHandle) : "",
      },
    };
    const r2 = await fetch(`/api/auth/login/finish?token=${encodeURIComponent(d1.token)}`, {
      method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload),
    });
    const d2 = await r2.json();
    if (!r2.ok) throw new Error(d2.error || "login rejected");

    msg.textContent = "Signed in!";
    await refreshAuth();
  } catch (err) {
    msg.textContent = err.message;
  }
}

// --- Map & Data Fetching ---
function initMap() {
  if (map) return;
  const h = HUBS[state.hub];
  map = new maplibregl.Map({
    container: "map",
    style: {
      version: 8,
      sources: {
        cartoDark: {
          type: "raster",
          tiles: [
            "https://a.basemaps.cartocdn.com/dark_all/{z}/{x}/{y}@2x.png",
            "https://b.basemaps.cartocdn.com/dark_all/{z}/{x}/{y}@2x.png",
          ],
          tileSize: 256,
          attribution: "&copy; OpenStreetMap &copy; CARTO",
        },
      },
      layers: [{ id: "carto-dark", type: "raster", source: "cartoDark" }],
    },
    center: [h.lon, h.lat],
    zoom: h.zoom,
  });
  map.addControl(new maplibregl.NavigationControl({ showCompass: true }), "top-right");
  map.on("click", (e) => {
    if (!state.pickingLocation) return;
    setReportPin(e.lngLat.lat, e.lngLat.lng, "Dropped Pin");
    exitPickMode(true);
  });
}

function setReportPin(lat, lon, label) {
  document.getElementById("report-lat").value = lat.toFixed(5);
  document.getElementById("report-lon").value = lon.toFixed(5);
  document.getElementById("report-pin-label").textContent = `${label} (${lat.toFixed(4)}, ${lon.toFixed(4)})`;
}

function exitPickMode(reopenReport) {
  state.pickingLocation = false;
  document.getElementById("pick-banner").classList.add("hidden");
  document.getElementById("radar-chips").classList.remove("hidden");
  if (reopenReport) {
    detailBackdrop.classList.remove("hidden");
    reportSheet.classList.remove("hidden");
  }
}

async function fetchViewData() {
  const h = HUBS[state.hub];
  const buildParams = (viewName) => {
    const p = new URLSearchParams({ view: viewName, limit: "250" });
    if (state.domain !== "ALL") p.set("domain", state.domain);
    if (state.search.trim()) p.set("q", state.search.trim());
    if (state.rangeKM > 0 && state.hub !== "global") {
      p.set("lat", String(h.lat));
      p.set("lon", String(h.lon));
      p.set("radius_km", String(state.rangeKM));
    }
    return p.toString();
  };

  try {
    const [viewRes, radarRes, feedsRes] = await Promise.all([
      fetch(`/api/events?${buildParams(state.view === "radar" ? "radar" : state.view)}`),
      fetch(`/api/events?${buildParams("radar")}`),
      fetch("/api/feeds"),
    ]);
    const viewData = await viewRes.json();
    const radarData = await radarRes.json();
    const feedsData = await feedsRes.json();

    state.events = viewData.events || [];
    state.radarEvents = radarData.events || [];
    state.feeds = feedsData.feeds || [];

    renderSourcesSummary();
    if (state.view === "radar") renderMarkers();
    else renderFeedStage();
  } catch (err) {
    console.error("Failed loading Frequency API:", err);
  }
}

function renderSourcesSummary() {
  const ok = state.feeds.filter((f) => f.status === "ok").length;
  sourcesCount.textContent = `${ok}/${state.feeds.length}`;
  document.getElementById("sources-list").innerHTML = state.feeds
    .map((f) => `
      <div class="f-kv f-row f-row--between">
        <div>
          <strong>${esc(f.name)}</strong>
          <span class="f-badge ${f.status === "ok" ? "f-badge--ok" : "f-badge--warn"}">${esc(f.status.toUpperCase())}</span>
          <div class="f-dim f-mono">${esc(f.feed_id)} · ${(f.regions || []).join(", ")} · ${esc(f.license_name)}</div>
        </div>
        <div class="f-mono f-dim" style="text-align:right">
          <div>${f.event_count} events</div>
          <div>${f.latency_ms} ms</div>
        </div>
      </div>`)
    .join("");
}

function cardHTML(ev, ongoingTag = false) {
  const isUnverified = ev.source_tier === "UNVERIFIED_REPORT";
  const ptBadge =
    isUnverified ? "f-badge--warn" :
    ev.post_type === "OFFICIAL_BULLETIN" ? "f-badge--ok" :
    ev.post_type === "PRESS_RELEASE" || ev.post_type === "INVESTIGATIVE_BRIEF" ? "f-badge--info" : "";
  const sevBadge = ev.severity >= 4 ? "f-badge--crit" : ev.severity === 3 ? "f-badge--warn" : "";
  const c = ev.community || { confirm_count: 0, resolved_count: 0, flag_count: 0 };

  return `
    <article class="f-card" data-id="${esc(ev.id)}" tabindex="0">
      <div class="f-row f-row--between">
        <div class="f-row f-row--wrap">
          <span class="f-badge ${ptBadge}">${isUnverified ? "UNVERIFIED" : ptLabel(ev.post_type)}</span>
          <span class="f-badge">${esc(ev.domain)}</span>
          ${ev.is_nominal ? `<span class="f-badge f-badge--ok">NOMINAL</span>` : `<span class="f-badge ${sevBadge}">SEV ${ev.severity}</span>`}
          ${ongoingTag ? `<span class="f-badge">ONGOING</span>` : ""}
          ${ev.media?.length ? `<span class="f-badge f-badge--info">MEDIA</span>` : ""}
        </div>
        <span class="f-dim f-mono">${relTime(ev.occurred_at)}</span>
      </div>
      <h3 class="f-card__title">${esc(ev.title)}</h3>
      <p class="f-card__body">${esc(ev.summary)}</p>
      <div class="f-row f-row--between f-dim">
        <span>${esc(ev.geometry?.place_name || ev.domain)}</span>
        <span class="f-mono">${c.confirm_count > 0 ? `${c.confirm_count} tuned in · ` : ""}${esc(ev.sources?.[0]?.name || ev.feed_id)}</span>
      </div>
    </article>`;
}

function renderFeedStage() {
  const meta = VIEW_META[state.view] || VIEW_META.stream;
  viewHeading.textContent = meta.title;
  viewSubtitle.textContent = meta.sub;

  if (state.view === "static") {
    viewNotice.className = "f-notice f-notice--warn";
    viewNotice.textContent = "Static shows the raw chronological firehose, including unverified eyewitness reports. Tune In to help corroborate.";
  } else {
    viewNotice.className = "f-notice hidden";
  }

  const nominalCount = state.radarEvents.filter((e) => e.is_nominal).length;
  if (state.view === "stream" && nominalCount > 0) {
    baselineStrip.classList.remove("hidden");
    baselineStrip.innerHTML = `
      <span><strong style="color:var(--ok)">${nominalCount} live sensors nominal</strong> in your area (rail hubs &amp; river gauges)</span>
      <button class="f-btn f-btn--sm" id="jump-radar-btn" type="button">View on Radar</button>`;
    document.getElementById("jump-radar-btn")?.addEventListener("click", () => switchView("radar"));
  } else {
    baselineStrip.classList.add("hidden");
  }

  if (!state.events.length) {
    feedList.innerHTML = `<div class="f-notice">No active signals in this scope. Try widening your Range Dial.</div>`;
    return;
  }

  if (state.view === "stream") {
    const fresh = state.events.filter((e) => !isOngoing(e.occurred_at));
    const ongoing = state.events.filter((e) => isOngoing(e.occurred_at));
    let html = fresh.map((e) => cardHTML(e, false)).join("");
    if (ongoing.length) {
      html += `<span class="section-label" style="margin-top:8px">Ongoing Long-Term Advisories (${ongoing.length})</span>`;
      html += ongoing.map((e) => cardHTML(e, true)).join("");
    }
    feedList.innerHTML = html;
  } else {
    feedList.innerHTML = state.events.map((e) => cardHTML(e, false)).join("");
  }

  feedList.querySelectorAll(".f-card").forEach((c) => {
    c.addEventListener("click", () => {
      const ev = state.events.find((e) => e.id === c.dataset.id);
      if (ev) openDetail(ev);
    });
  });
}

function renderMarkers() {
  for (const m of markers) m.remove();
  markers = [];
  if (!map) return;
  for (const ev of state.radarEvents) {
    if (ev.geometry?.lat == null || ev.geometry?.lon == null) continue;
    const el = document.createElement("div");
    el.className = "freq-marker";
    el.style.background = sevColor(ev.severity);
    el.title = ev.title;
    el.addEventListener("click", (e) => { e.stopPropagation(); openDetail(ev); });
    markers.push(new maplibregl.Marker({ element: el }).setLngLat([ev.geometry.lon, ev.geometry.lat]).addTo(map));
  }
}

function openDetail(ev) {
  state.activeEvent = ev;
  const tierClass = ev.source_tier === "OFFICIAL_TELEMETRY" ? "f-badge--ok" : ev.source_tier === "UNVERIFIED_REPORT" ? "f-badge--warn" : "f-badge--info";
  document.getElementById("detail-badges").innerHTML = `
    <span class="f-badge ${tierClass}">${esc(ev.source_tier)}</span>
    <span class="f-badge">${ptLabel(ev.post_type)}</span>
    <span class="f-badge">${esc(ev.domain)}</span>
    <span class="f-badge ${ev.severity >= 4 ? "f-badge--crit" : ""}">SEV ${ev.severity}/5</span>`;
  document.getElementById("detail-title").textContent = ev.title;
  document.getElementById("detail-summary").textContent = ev.summary || "No additional details.";

  const c = ev.community || { confirm_count: 0, resolved_count: 0, flag_count: 0 };
  document.getElementById("sig-confirm").textContent = String(c.confirm_count);
  document.getElementById("sig-resolve").textContent = String(c.resolved_count);
  document.getElementById("sig-flag").textContent = String(c.flag_count);
  document.getElementById("signal-feedback").textContent = "";

  // Media attachments
  const mediaWrap = document.getElementById("detail-media-wrap");
  const mediaEl = document.getElementById("detail-media");
  if (ev.media?.length) {
    mediaWrap.classList.remove("hidden");
    mediaEl.innerHTML = ev.media.map((m) => `
      <div class="f-stack" style="--gap:6px">
        ${m.kind === "IMAGE" ? `<img class="media-img" src="${esc(m.url)}" alt="Uploaded evidence">` : `<a class="f-btn f-btn--sm" href="${esc(m.url)}" target="_blank">Download Attached PDF</a>`}
        <div class="f-row f-row--wrap f-dim f-mono">
          <span>SHA-256: ${esc(m.original_sha256.slice(0, 12))}…</span>
          ${m.metadata_stripped ? `<span class="f-badge f-badge--ok">EXIF STRIPPED</span>` : ""}
          ${m.duplicate_of_id ? `<span class="f-badge f-badge--warn">DUPLICATE MEDIA DETECTED</span>` : ""}
        </div>
      </div>`).join("");
  } else {
    mediaWrap.classList.add("hidden");
  }

  const coords = ev.geometry?.lat != null ? `${ev.geometry.lat.toFixed(4)}, ${ev.geometry.lon.toFixed(4)}` : "Non-Geographic (Global)";
  document.getElementById("detail-meta").innerHTML = `
    <div class="f-kv"><span class="f-kv__k">Location</span><span class="f-kv__v">${esc(ev.geometry?.place_name || "—")}</span></div>
    <div class="f-kv"><span class="f-kv__k">Coordinates</span><span class="f-kv__v">${esc(coords)}</span></div>
    <div class="f-kv"><span class="f-kv__k">Observed (UTC)</span><span class="f-kv__v">${esc(new Date(ev.occurred_at).toISOString().replace("T", " ").slice(0, 19))}</span></div>
    <div class="f-kv"><span class="f-kv__k">Author Tier</span><span class="f-kv__v">${esc(ev.author_tier)}</span></div>`;

  const mEntries = Object.entries(ev.raw_metrics || {});
  if (ev.systemic_meta?.cve_id) {
    mEntries.push(["CVE", ev.systemic_meta.cve_id]);
    if (ev.systemic_meta.cisa_kev) mEntries.push(["CISA KEV", "Actively Exploited"]);
  }
  const mWrap = document.getElementById("detail-metrics-wrap");
  if (mEntries.length) {
    mWrap.classList.remove("hidden");
    document.getElementById("detail-metrics").innerHTML = mEntries
      .map(([k, v]) => `<div class="f-kv"><span class="f-kv__k">${esc(k)}</span><span class="f-kv__v">${esc(v)}</span></div>`)
      .join("");
  } else {
    mWrap.classList.add("hidden");
  }

  document.getElementById("detail-sources").innerHTML = (ev.sources || [])
    .map((s) => `
      <a class="f-kv source-link" href="${esc(s.url)}" target="_blank" rel="noopener noreferrer">
        <div>
          <strong>${esc(s.name)}</strong>
          <div class="f-dim f-mono">${esc(s.license_name)} · ${esc(s.license_tier)}</div>
        </div>
        <i data-lucide="external-link" class="ic"></i>
      </a>`)
    .join("");

  if (window.lucide) window.lucide.createIcons();
  reportSheet.classList.add("hidden");
  detailBackdrop.classList.remove("hidden");
  detailSheet.classList.remove("hidden");
}

function closeSheets() {
  detailBackdrop.classList.add("hidden");
  detailSheet.classList.add("hidden");
  reportSheet.classList.add("hidden");
}

function switchView(nextView) {
  state.view = nextView;
  document.querySelectorAll(".rail-btn[data-view]").forEach((b) => b.classList.toggle("is-active", b.dataset.view === nextView));
  if (nextView === "radar") {
    stageFeed.classList.add("hidden");
    stageRadar.classList.remove("hidden");
    initMap();
    setTimeout(() => map?.resize(), 50);
  } else {
    stageRadar.classList.add("hidden");
    stageFeed.classList.remove("hidden");
  }
  fetchViewData();
}

function connectSSE() {
  const es = new EventSource("/api/stream");
  es.addEventListener("connected", () => liveDot.classList.remove("offline"));
  es.addEventListener("feed_updated", () => fetchViewData());
  es.addEventListener("report_created", () => fetchViewData());
  es.addEventListener("event_updated", () => fetchViewData());
  es.onerror = () => liveDot.classList.add("offline");
}

// --- Event Wiring ---
scopeTrigger.addEventListener("click", () => scopePopover.classList.toggle("hidden"));
hubSelect.addEventListener("change", () => {
  state.hub = hubSelect.value;
  if (state.hub === "global") state.rangeKM = 0;
  else if (state.rangeKM === 0) state.rangeKM = 250;
  updateScopeLabel();
  const h = HUBS[state.hub];
  document.getElementById("report-lat").value = h.lat;
  document.getElementById("report-lon").value = h.lon;
  if (map) map.flyTo({ center: [h.lon, h.lat], zoom: h.zoom });
  fetchViewData();
});

document.querySelectorAll("#range-chips .f-chip").forEach((c) => c.addEventListener("click", () => {
  document.querySelectorAll("#range-chips .f-chip").forEach((x) => x.classList.remove("is-active"));
  c.classList.add("is-active");
  state.rangeKM = Number(c.dataset.range);
  updateScopeLabel();
  scopePopover.classList.add("hidden");
  fetchViewData();
}));

document.querySelectorAll("#domain-chips .f-chip, #radar-chips .f-chip").forEach((c) => c.addEventListener("click", () => {
  state.domain = c.dataset.domain;
  document.querySelectorAll("#domain-chips .f-chip, #radar-chips .f-chip").forEach((x) =>
    x.classList.toggle("is-active", x.dataset.domain === state.domain)
  );
  fetchViewData();
}));

document.querySelectorAll(".rail-btn[data-view]").forEach((b) => b.addEventListener("click", () => switchView(b.dataset.view)));

// + Report Sheet
document.getElementById("open-report-btn").addEventListener("click", () => {
  detailSheet.classList.add("hidden");
  detailBackdrop.classList.remove("hidden");
  reportSheet.classList.remove("hidden");
});
document.getElementById("report-close").addEventListener("click", closeSheets);
document.getElementById("report-non-geo").addEventListener("change", (e) => {
  document.getElementById("report-coords-row").classList.toggle("hidden", e.target.checked);
});
document.getElementById("pick-on-map-btn").addEventListener("click", () => {
  state.pickingLocation = true;
  closeSheets();
  switchView("radar");
  document.getElementById("radar-chips").classList.add("hidden");
  document.getElementById("pick-banner").classList.remove("hidden");
});
document.getElementById("pick-cancel-btn").addEventListener("click", () => exitPickMode(true));
document.getElementById("use-gps-btn").addEventListener("click", () => {
  if (!navigator.geolocation) return;
  navigator.geolocation.getCurrentPosition((pos) => {
    setReportPin(pos.coords.latitude, pos.coords.longitude, "My GPS");
  });
});

document.getElementById("report-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const errBox = document.getElementById("report-error");
  const submitBtn = document.getElementById("report-submit");
  errBox.classList.add("hidden");
  submitBtn.disabled = true;
  submitBtn.textContent = "Verifying & Publishing...";

  try {
    const fd = new FormData(e.target);
    if (!state.user) {
      const pow = await solvePoW();
      fd.set("pow_salt", pow.salt);
      fd.set("pow_nonce", pow.nonce);
      fd.set("pow_signature", pow.signature);
      fd.set("pow_expires_at", String(pow.expires_at));
    }
    const res = await fetch("/api/reports", { method: "POST", body: fd });
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || "failed to submit report");

    e.target.reset();
    closeSheets();
    switchView("static");
  } catch (err) {
    errBox.textContent = err.message;
    errBox.classList.remove("hidden");
  } finally {
    submitBtn.disabled = false;
    submitBtn.textContent = "Publish Report";
  }
});

// Tune In / Resolved / Tune Out buttons
document.querySelectorAll("#signal-actions button[data-signal]").forEach((btn) => {
  btn.addEventListener("click", async () => {
    if (!state.activeEvent) return;
    const fb = document.getElementById("signal-feedback");
    fb.textContent = "Submitting signal...";
    try {
      const payload = { action: btn.dataset.signal };
      if (!state.user) {
        const pow = await solvePoW();
        payload.pow_salt = pow.salt;
        payload.pow_nonce = pow.nonce;
        payload.pow_signature = pow.signature;
        payload.pow_expires_at = pow.expires_at;
      }
      const res = await fetch(`/api/events/${encodeURIComponent(state.activeEvent.id)}/signal`, {
        method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload),
      });
      const updated = await res.json();
      if (!res.ok) throw new Error(updated.error || "signal rejected");
      openDetail(updated);
      document.getElementById("signal-feedback").textContent = "Signal recorded.";
      fetchViewData();
    } catch (err) {
      fb.textContent = err.message;
    }
  });
});

// Auth & Sources dialogs
document.getElementById("auth-btn").addEventListener("click", () => authDialog.showModal());
document.getElementById("auth-close").addEventListener("click", () => authDialog.close());
document.getElementById("passkey-register-btn").addEventListener("click", registerPasskey);
document.getElementById("passkey-login-btn").addEventListener("click", loginPasskey);
document.getElementById("passkey-logout-btn").addEventListener("click", async () => {
  await fetch("/api/auth/logout", { method: "POST" });
  await refreshAuth();
});

let searchTimer;
searchInput.addEventListener("input", () => {
  clearTimeout(searchTimer);
  searchTimer = setTimeout(() => { state.search = searchInput.value; fetchViewData(); }, 200);
});

document.getElementById("detail-close").addEventListener("click", closeSheets);
detailBackdrop.addEventListener("click", closeSheets);
document.getElementById("sources-btn").addEventListener("click", () => sourcesDialog.showModal());
document.getElementById("sources-close").addEventListener("click", () => sourcesDialog.close());

if (window.lucide) window.lucide.createIcons();
updateScopeLabel();
refreshAuth();
fetchViewData();
connectSSE();
