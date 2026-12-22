const HUBS = {
  zurich: { label: "Zürich", lat: 47.3769, lon: 8.5417, zoom: 8.8 },
  bern:   { label: "Bern",   lat: 46.9480, lon: 7.4474, zoom: 8.8 },
  berlin: { label: "Berlin", lat: 52.5200, lon: 13.4050, zoom: 6.8 },
  dach:   { label: "DACH",   lat: 47.9000, lon: 9.8000, zoom: 5.7 },
  global: { label: "Global", lat: 25.0000, lon: 10.0000, zoom: 1.6 },
};

const VIEW_META = {
  stream:  { title: "Stream",  sub: "Verified telemetry, official bulletins, press releases & corroborated threads." },
  static:  { title: "Static",  sub: "Unfiltered chronological firehose — all incoming signals, raw observations & tips." },
  digital: { title: "Digital Grid", sub: "Borderless systemic events — active CVEs, cloud outages & major global alerts." },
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
const stageFeed = document.getElementById("stage-feed");
const stageRadar = document.getElementById("stage-radar");
const viewHeading = document.getElementById("view-heading");
const viewSubtitle = document.getElementById("view-subtitle");
const viewNotice = document.getElementById("view-notice");
const baselineStrip = document.getElementById("baseline-strip");
const feedList = document.getElementById("feed-list");
const detailBackdrop = document.getElementById("detail-backdrop");
const detailSheet = document.getElementById("detail-sheet");
const sourcesDialog = document.getElementById("sources-dialog");
const sourcesList = document.getElementById("sources-list");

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

function isOngoing(iso) {
  return Date.now() - new Date(iso).getTime() > 7 * 86400 * 1000;
}

function updateScopeLabel() {
  const h = HUBS[state.hub];
  const r = state.rangeKM === 0 || state.hub === "global" ? "Global" : `${state.rangeKM} km`;
  scopeLabel.textContent = `${h.label} · ${r}`;
}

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
}

async function fetchViewData() {
  const h = HUBS[state.hub];
  const buildParams = (viewName) => {
    const p = new URLSearchParams({ view: viewName, limit: "250" });
    if (state.domain !== "ALL") p.set("domain", state.domain);
    if (state.search.trim()) p.set("q", state.search.trim());
    if (viewName !== "digital" && state.rangeKM > 0 && state.hub !== "global") {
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
    if (state.view === "radar") {
      renderMarkers();
    } else {
      renderFeedStage();
    }
  } catch (err) {
    console.error("Failed loading Frequency API:", err);
  }
}

function renderSourcesSummary() {
  const ok = state.feeds.filter((f) => f.status === "ok").length;
  sourcesCount.textContent = `${ok}/${state.feeds.length}`;
  sourcesList.innerHTML = state.feeds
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
  const ptBadge =
    ev.post_type === "OFFICIAL_BULLETIN" ? "f-badge--ok" :
    ev.post_type === "PRESS_RELEASE" || ev.post_type === "INVESTIGATIVE_BRIEF" ? "f-badge--info" : "";
  const sevBadge = ev.severity >= 4 ? "f-badge--crit" : ev.severity === 3 ? "f-badge--warn" : "";
  return `
    <article class="f-card" data-id="${esc(ev.id)}" tabindex="0">
      <div class="f-row f-row--between">
        <div class="f-row f-row--wrap">
          <span class="f-badge ${ptBadge}">${ptLabel(ev.post_type)}</span>
          <span class="f-badge">${esc(ev.domain)}</span>
          ${ev.is_nominal ? `<span class="f-badge f-badge--ok">NOMINAL</span>` : `<span class="f-badge ${sevBadge}">SEV ${ev.severity}</span>`}
          ${ongoingTag ? `<span class="f-badge">ONGOING</span>` : ""}
        </div>
        <span class="f-dim f-mono">${relTime(ev.occurred_at)}</span>
      </div>
      <h3 class="f-card__title">${esc(ev.title)}</h3>
      <p class="f-card__body">${esc(ev.summary)}</p>
      <div class="f-row f-row--between f-dim">
        <span>${esc(ev.geometry?.place_name || ev.domain)}</span>
        <span>${esc(ev.sources?.[0]?.name || ev.feed_id)}</span>
      </div>
    </article>`;
}

function renderFeedStage() {
  const meta = VIEW_META[state.view] || VIEW_META.stream;
  viewHeading.textContent = meta.title;
  viewSubtitle.textContent = meta.sub;

  // Static raw warning banner
  if (state.view === "static") {
    viewNotice.className = "f-notice f-notice--warn";
    viewNotice.textContent = "Static shows the raw chronological firehose (including baseline ticks and unverified eyewitness tips once enabled).";
  } else {
    viewNotice.className = "f-notice hidden";
  }

  // Quiet Live Baseline strip on Stream (replaces 7 "Rail Normal" spam cards!)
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
    feedList.innerHTML = `<div class="f-notice">No active signals in this scope. Try widening your Range Dial or checking <strong>Digital Grid</strong>.</div>`;
    return;
  }

  // In Stream, cleanly separate fresh breaking events from >7d ongoing advisories.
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
    el.addEventListener("click", (e) => {
      e.stopPropagation();
      openDetail(ev);
    });
    markers.push(new maplibregl.Marker({ element: el }).setLngLat([ev.geometry.lon, ev.geometry.lat]).addTo(map));
  }
}

function openDetail(ev) {
  document.getElementById("detail-badges").innerHTML = `
    <span class="f-badge f-badge--ok">${esc(ev.source_tier)}</span>
    <span class="f-badge">${ptLabel(ev.post_type)}</span>
    <span class="f-badge">${esc(ev.domain)}</span>
    <span class="f-badge ${ev.severity >= 4 ? "f-badge--crit" : ""}">SEV ${ev.severity}/5</span>`;
  document.getElementById("detail-title").textContent = ev.title;
  document.getElementById("detail-summary").textContent = ev.summary || "No additional details.";

  const coords = ev.geometry?.lat != null ? `${ev.geometry.lat.toFixed(4)}, ${ev.geometry.lon.toFixed(4)}` : "Non-Geographic (Global)";
  document.getElementById("detail-meta").innerHTML = `
    <div class="f-kv"><span class="f-kv__k">Location</span><span class="f-kv__v">${esc(ev.geometry?.place_name || "—")}</span></div>
    <div class="f-kv"><span class="f-kv__k">Coordinates</span><span class="f-kv__v">${esc(coords)}</span></div>
    <div class="f-kv"><span class="f-kv__k">Observed (UTC)</span><span class="f-kv__v">${esc(new Date(ev.occurred_at).toISOString().replace("T", " ").slice(0, 19))}</span></div>
    <div class="f-kv"><span class="f-kv__k">Topology</span><span class="f-kv__v">${esc(ev.topology)}</span></div>`;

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
  detailBackdrop.classList.remove("hidden");
  detailSheet.classList.remove("hidden");
}

function closeDetail() {
  detailBackdrop.classList.add("hidden");
  detailSheet.classList.add("hidden");
}

function switchView(nextView) {
  state.view = nextView;
  document.querySelectorAll(".rail-btn").forEach((b) => b.classList.toggle("is-active", b.dataset.view === nextView));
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
  es.onerror = () => liveDot.classList.add("offline");
}

// Event Wiring
scopeTrigger.addEventListener("click", () => scopePopover.classList.toggle("hidden"));
hubSelect.addEventListener("change", () => {
  state.hub = hubSelect.value;
  if (state.hub === "global") state.rangeKM = 0;
  else if (state.rangeKM === 0) state.rangeKM = 250;
  updateScopeLabel();
  if (map) {
    const h = HUBS[state.hub];
    map.flyTo({ center: [h.lon, h.lat], zoom: h.zoom });
  }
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

document.querySelectorAll(".rail-btn").forEach((b) => b.addEventListener("click", () => switchView(b.dataset.view)));

let searchTimer;
searchInput.addEventListener("input", () => {
  clearTimeout(searchTimer);
  searchTimer = setTimeout(() => {
    state.search = searchInput.value;
    fetchViewData();
  }, 200);
});

document.getElementById("detail-close").addEventListener("click", closeDetail);
detailBackdrop.addEventListener("click", closeDetail);
document.getElementById("sources-btn").addEventListener("click", () => sourcesDialog.showModal());
document.getElementById("sources-close").addEventListener("click", () => sourcesDialog.close());

if (window.lucide) window.lucide.createIcons();
updateScopeLabel();
fetchViewData();
connectSSE();
