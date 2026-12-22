const HUBS = {
  zurich: { lat: 47.3769, lon: 8.5417, zoom: 9.2 },
  bern:   { lat: 46.9480, lon: 7.4474, zoom: 9.2 },
  berlin: { lat: 52.5200, lon: 13.4050, zoom: 7.2 },
  dach:   { lat: 48.2000, lon: 10.2000, zoom: 5.5 },
  global: { lat: 28.0000, lon: 10.0000, zoom: 1.7 },
};

const state = {
  hub: "zurich",
  rangeKM: 250,
  domain: "ALL",
  search: "",
  feedTab: "local",
  mobileView: "radar",
  events: [],
  feeds: [],
};

let map = null;
let markers = [];

// DOM elements
const hubSelect = document.getElementById("hub-select");
const rangeSelect = document.getElementById("range-select");
const searchInput = document.getElementById("search-input");
const eventCounter = document.getElementById("event-counter");
const liveStatus = document.getElementById("live-status");
const feedList = document.getElementById("feed-list");
const countLocal = document.getElementById("count-local");
const countDigital = document.getElementById("count-digital");
const detailBackdrop = document.getElementById("detail-backdrop");
const detailSheet = document.getElementById("detail-sheet");
const sourcesDialog = document.getElementById("sources-dialog");
const sourcesList = document.getElementById("sources-list");

function initMap() {
  const start = HUBS[state.hub];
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
            "https://c.basemaps.cartocdn.com/dark_all/{z}/{x}/{y}@2x.png",
          ],
          tileSize: 256,
          attribution: "&copy; OpenStreetMap &copy; CARTO",
        },
      },
      layers: [
        { id: "carto-dark-layer", type: "raster", source: "cartoDark" },
      ],
    },
    center: [start.lon, start.lat],
    zoom: start.zoom,
    attributionControl: true,
  });

  map.addControl(new maplibregl.NavigationControl({ showCompass: true }), "top-right");
}

function severityColor(sev) {
  if (sev >= 5) return "#ef4444";
  if (sev === 4) return "#f97316";
  if (sev === 3) return "#f59e0b";
  if (sev === 2) return "#38bdf8";
  return "#22c55e";
}

function relativeTime(iso) {
  const diffSec = Math.max(0, Math.floor((Date.now() - new Date(iso).getTime()) / 1000));
  if (diffSec < 60) return `${diffSec}s ago`;
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m ago`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h ago`;
  return `${Math.floor(diffSec / 86400)}d ago`;
}

function escapeHTML(str) {
  return String(str ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
}

async function loadData() {
  const hub = HUBS[state.hub];
  const params = new URLSearchParams();
  if (state.domain !== "ALL") params.set("domain", state.domain);
  if (state.search.trim()) params.set("q", state.search.trim());
  params.set("limit", "250");

  try {
    const [evRes, feedRes] = await Promise.all([
      fetch(`/api/events?${params.toString()}`),
      fetch("/api/feeds"),
    ]);
    const evData = await evRes.json();
    const feedData = await feedRes.json();

    state.events = evData.events || [];
    state.feeds = feedData.feeds || [];
    renderAll(hub);
  } catch (err) {
    console.error("Failed to fetch events:", err);
  }
}

function haversineKM(lat1, lon1, lat2, lon2) {
  const toRad = (d) => (d * Math.PI) / 180;
  const dLat = toRad(lat2 - lat1);
  const dLon = toRad(lon2 - lon1);
  const a =
    Math.sin(dLat / 2) ** 2 +
    Math.cos(toRad(lat1)) * Math.cos(toRad(lat2)) * Math.sin(dLon / 2) ** 2;
  return 6371 * 2 * Math.atan2(Math.sqrt(a), Math.sqrt(1 - a));
}

function partitionEvents(hub) {
  const local = [];
  const digital = [];

  for (const ev of state.events) {
    const isNonGeo = ev.topology === "NON_GEO_SYSTEMIC" || ev.geometry?.lat == null;
    if (isNonGeo) {
      digital.push(ev);
      continue;
    }
    if (ev.severity >= 4) {
      digital.push(ev);
    }
    if (state.rangeKM === 0 || state.hub === "global") {
      local.push(ev);
    } else {
      const dist = haversineKM(hub.lat, hub.lon, ev.geometry.lat, ev.geometry.lon);
      if (dist <= state.rangeKM) {
        local.push(ev);
      }
    }
  }
  return { local, digital };
}

function renderAll(hub) {
  const { local, digital } = partitionEvents(hub);
  countLocal.textContent = String(local.length);
  countDigital.textContent = String(digital.length);
  eventCounter.textContent = `${state.events.length} signals`;

  renderMarkers(local);
  renderFeed(state.feedTab === "local" ? local : digital);
  renderSources();
}

function renderMarkers(geoEvents) {
  for (const m of markers) m.remove();
  markers = [];
  if (!map) return;

  for (const ev of geoEvents) {
    if (ev.geometry?.lat == null || ev.geometry?.lon == null) continue;
    const el = document.createElement("div");
    el.className = "freq-marker";
    el.style.background = severityColor(ev.severity);
    el.title = ev.title;
    el.addEventListener("click", (e) => {
      e.stopPropagation();
      openDetail(ev);
    });

    const marker = new maplibregl.Marker({ element: el })
      .setLngLat([ev.geometry.lon, ev.geometry.lat])
      .addTo(map);
    markers.push(marker);
  }
}

function postTypeLabel(pt) {
  switch (pt) {
    case "OFFICIAL_BULLETIN": return "OFFICIAL";
    case "PRESS_RELEASE": return "PRESS RELEASE";
    case "INVESTIGATIVE_BRIEF": return "BRIEF";
    default: return "LIVE";
  }
}

function renderFeed(items) {
  if (!items.length) {
    feedList.innerHTML = `<div class="empty-state">No signals match the current radius &amp; filters. Try widening Range to Global.</div>`;
    return;
  }

  feedList.innerHTML = items
    .map((ev) => {
      const ptClass =
        ev.post_type === "OFFICIAL_BULLETIN"
          ? "badge-official"
          : ev.post_type === "PRESS_RELEASE"
          ? "badge-press"
          : "";
      const sevClass = ev.severity >= 3 ? `badge-sev-${ev.severity}` : "";
      const place = ev.geometry?.place_name || ev.domain;

      return `
        <article class="event-card" data-id="${escapeHTML(ev.id)}" tabindex="0">
          <div class="card-top">
            <div class="badge-row">
              <span class="badge ${ptClass}">${postTypeLabel(ev.post_type)}</span>
              <span class="badge">${escapeHTML(ev.domain)}</span>
              <span class="badge ${sevClass}">SEV ${ev.severity}</span>
            </div>
            <span class="card-time">${relativeTime(ev.occurred_at)}</span>
          </div>
          <h3 class="card-title">${escapeHTML(ev.title)}</h3>
          <p class="card-summary">${escapeHTML(ev.summary)}</p>
          <div class="card-footer">
            <span>${escapeHTML(place)}</span>
            <span>${escapeHTML(ev.sources?.[0]?.name || ev.feed_id)}</span>
          </div>
        </article>
      `;
    })
    .join("");

  feedList.querySelectorAll(".event-card").forEach((card) => {
    card.addEventListener("click", () => {
      const ev = state.events.find((e) => e.id === card.dataset.id);
      if (ev) {
        if (ev.geometry?.lat != null && ev.geometry?.lon != null && map) {
          map.flyTo({ center: [ev.geometry.lon, ev.geometry.lat], zoom: Math.max(map.getZoom(), 9) });
        }
        openDetail(ev);
      }
    });
  });
}

function openDetail(ev) {
  document.getElementById("detail-badges").innerHTML = `
    <span class="badge badge-official">${escapeHTML(ev.source_tier)}</span>
    <span class="badge">${postTypeLabel(ev.post_type)}</span>
    <span class="badge">${escapeHTML(ev.domain)}</span>
    <span class="badge badge-sev-${ev.severity}">SEV ${ev.severity}/5</span>
  `;
  document.getElementById("detail-title").textContent = ev.title;
  document.getElementById("detail-summary").textContent = ev.summary || "No additional description provided.";

  const coords =
    ev.geometry?.lat != null && ev.geometry?.lon != null
      ? `${ev.geometry.lat.toFixed(4)}, ${ev.geometry.lon.toFixed(4)}`
      : "Non-Geographic (Global)";

  document.getElementById("detail-meta").innerHTML = `
    <div class="meta-cell"><span class="meta-key">Location</span><span class="meta-val">${escapeHTML(ev.geometry?.place_name || "—")}</span></div>
    <div class="meta-cell"><span class="meta-key">Coordinates</span><span class="meta-val">${escapeHTML(coords)}</span></div>
    <div class="meta-cell"><span class="meta-key">Observed (UTC)</span><span class="meta-val">${escapeHTML(new Date(ev.occurred_at).toISOString().replace("T", " ").slice(0, 19))}</span></div>
    <div class="meta-cell"><span class="meta-key">Topology</span><span class="meta-val">${escapeHTML(ev.topology)}</span></div>
  `;

  const metricsWrap = document.getElementById("detail-metrics-wrap");
  const metricsEl = document.getElementById("detail-metrics");
  const metricEntries = Object.entries(ev.raw_metrics || {});
  if (ev.systemic_meta?.cve_id) {
    metricEntries.push(["CVE", ev.systemic_meta.cve_id]);
    if (ev.systemic_meta.cisa_kev) metricEntries.push(["CISA KEV", "Actively Exploited"]);
  }
  if (metricEntries.length) {
    metricsWrap.style.display = "block";
    metricsEl.innerHTML = metricEntries
      .map(([k, v]) => `<div class="meta-cell"><span class="meta-key">${escapeHTML(k)}</span><span class="meta-val">${escapeHTML(v)}</span></div>`)
      .join("");
  } else {
    metricsWrap.style.display = "none";
  }

  const sourcesEl = document.getElementById("detail-sources");
  sourcesEl.innerHTML = (ev.sources || [])
    .map(
      (s) => `
      <a class="source-item" href="${escapeHTML(s.url)}" target="_blank" rel="noopener noreferrer">
        <div>
          <span class="source-name">${escapeHTML(s.name)}</span>
          <span class="source-sub">${escapeHTML(s.license_name)} · ${escapeHTML(s.license_tier)}</span>
        </div>
        <span>↗</span>
      </a>`
    )
    .join("");

  detailBackdrop.classList.remove("hidden");
  detailSheet.classList.remove("hidden");
}

function closeDetail() {
  detailBackdrop.classList.add("hidden");
  detailSheet.classList.add("hidden");
}

function renderSources() {
  sourcesList.innerHTML = state.feeds
    .map((f) => {
      const statusBadge =
        f.status === "ok"
          ? `<span class="badge badge-official">OK</span>`
          : `<span class="badge badge-sev-3">${escapeHTML(f.status.toUpperCase())}</span>`;
      return `
        <div class="feed-row">
          <div>
            <div class="feed-row-title">${escapeHTML(f.name)} ${statusBadge}</div>
            <div class="feed-row-meta">${escapeHTML(f.feed_id)} · ${(f.regions || []).join(", ")} · ${escapeHTML(f.license_name)} (${escapeHTML(f.license_tier)})</div>
            ${f.last_error ? `<div class="feed-row-meta" style="color:#f59e0b;">Error: ${escapeHTML(f.last_error)}</div>` : ""}
          </div>
          <div class="feed-row-stats">
            <div>${f.event_count} events</div>
            <div>${f.latency_ms} ms</div>
          </div>
        </div>
      `;
    })
    .join("");
}

function connectSSE() {
  const es = new EventSource("/api/stream");
  es.addEventListener("connected", () => {
    liveStatus.textContent = "LIVE";
    liveStatus.classList.remove("offline");
  });
  es.addEventListener("feed_updated", () => {
    loadData();
  });
  es.onerror = () => {
    liveStatus.textContent = "RECONNECTING";
    liveStatus.classList.add("offline");
  };
}

// Event Listeners
hubSelect.addEventListener("change", () => {
  state.hub = hubSelect.value;
  if (state.hub === "global") {
    state.rangeKM = 0;
    rangeSelect.value = "0";
  } else if (state.rangeKM === 0) {
    state.rangeKM = 250;
    rangeSelect.value = "250";
  }
  const h = HUBS[state.hub];
  if (map) map.flyTo({ center: [h.lon, h.lat], zoom: h.zoom });
  renderAll(h);
});

rangeSelect.addEventListener("change", () => {
  state.rangeKM = Number(rangeSelect.value);
  renderAll(HUBS[state.hub]);
});

let searchTimer;
searchInput.addEventListener("input", () => {
  clearTimeout(searchTimer);
  searchTimer = setTimeout(() => {
    state.search = searchInput.value;
    loadData();
  }, 220);
});

document.querySelectorAll(".chip").forEach((btn) => {
  btn.addEventListener("click", () => {
    document.querySelectorAll(".chip").forEach((b) => b.classList.remove("active"));
    btn.classList.add("active");
    state.domain = btn.dataset.domain;
    loadData();
  });
});

document.querySelectorAll(".pane-tab").forEach((tab) => {
  tab.addEventListener("click", () => {
    document.querySelectorAll(".pane-tab").forEach((t) => {
      t.classList.remove("active");
      t.setAttribute("aria-selected", "false");
    });
    tab.classList.add("active");
    tab.setAttribute("aria-selected", "true");
    state.feedTab = tab.dataset.feedTab;
    renderAll(HUBS[state.hub]);
  });
});

document.querySelectorAll(".mobile-nav-btn").forEach((btn) => {
  btn.addEventListener("click", () => {
    const view = btn.dataset.mobileView;
    if (view === "sources") {
      sourcesDialog.showModal();
      return;
    }
    document.querySelectorAll(".mobile-nav-btn").forEach((b) => b.classList.remove("active"));
    btn.classList.add("active");
    const radarPane = document.getElementById("pane-radar");
    const feedPane = document.getElementById("pane-feed");

    if (view === "radar") {
      radarPane.classList.add("active");
      feedPane.classList.remove("active");
      if (map) setTimeout(() => map.resize(), 50);
    } else {
      radarPane.classList.remove("active");
      feedPane.classList.add("active");
      state.feedTab = view === "digital" ? "digital" : "local";
      renderAll(HUBS[state.hub]);
    }
  });
});

document.getElementById("detail-close").addEventListener("click", closeDetail);
detailBackdrop.addEventListener("click", closeDetail);
document.getElementById("sources-btn").addEventListener("click", () => sourcesDialog.showModal());
document.getElementById("sources-close").addEventListener("click", () => sourcesDialog.close());

// Boot
initMap();
loadData();
connectSSE();
