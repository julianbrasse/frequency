# Frequency — Data Feed Catalog (DACH + Global)

This catalog distills the live-verified public endpoints from our earlier feed audit, with **corrected license classifications** (flagging share-alike licenses like `ODbL-1.0` and `CC BY-SA 4.0` explicitly instead of treating them as frictionless commercial data) and organized into **V1 Core Feeds** vs. **Easy 1-File Expansion Feeds**.

---

## License Tiers

| Tier | Meaning | Policy |
| :--- | :--- | :--- |
| **`OPEN_COMMERCIAL`** | Public Domain, OGL, NLOD, DL-DE-BY, CC BY 4.0, etc. | Safe in all builds with standard attribution. |
| **`SHARE_ALIKE`** | `ODbL-1.0`, `CC BY-SA 4.0` | Fine for AGPL-3.0 OSS builds; requires share-alike compliance if redistributed in derivative databases. |
| **`ATTRIBUTION_OR_KEY`** | Requires free API key, custom `User-Agent`, or commercial permission for SaaS B2B. | Supported via env config / attribution drawer. |
| **`NON_COMMERCIAL`** | Explicitly non-commercial (e.g., `adsb.fi`, Open-Meteo free tier, RainViewer free tier). | Opt-in for personal/OSS instances only; never enabled in commercial B2B modes. |

---

## 1. V1 Core Launch Pack (DACH + Global)

### Switzerland (CH)
| Feed | Endpoint | Domain | License Tier | Notes & Known Quirks |
| :--- | :--- | :--- | :--- | :--- |
| **Alertswiss Polyalert** | `https://www.alert.swiss/content/alertswiss-internet/en/home/_jcr_content/polyalert.alertswiss_alerts.actual.json` | `HAZARD` | `OPEN_COMMERCIAL` (BABS OGD) | Official Swiss civil protection JSON (`/de/`, `/fr/`, `/en/`, `/it/`). |
| **Existenz.ch BAFU Hydro** | `https://api.existenz.ch/apiv1/hydro/latest?locations=2099,2243&parameters=flow,height` | `HYDRO` | `OPEN_COMMERCIAL` (BAFU OGD) | Live Limmat/Aare/Rhine river flow & level every 10 min. |
| **Swiss Transit (`transport.opendata.ch`)** | `https://transport.opendata.ch/v1/stationboard?station=Zürich HB` | `TRANSIT` | `ATTRIBUTION_OR_KEY` (Community API) | Keyless JSON for live delays; cache 60s (30 req/min fair cap). Migrate to `data.sbb.ch` / `opentransportdata.swiss` at scale. |
| **SBB OpenDataSoft (`data.sbb.ch`)** | `https://data.sbb.ch/api/explore/v2.1/catalog/datasets/ist-daten-sbb/records` | `TRANSIT` | `OPEN_COMMERCIAL` (OGD-CH) | Official SBB ops JSON (avoid scraping `sbb.ch` RSS which returns 403 WAF). |
| **MeteoAlarm CH** | `https://api.meteoalarm.org/edr/v1/collections?f=json` | `WEATHER` | `OPEN_COMMERCIAL` (CC BY 4.0) | Official European CAP weather warning polygons. |

### Germany (DE) & Austria (AT)
| Feed | Endpoint | Domain | License Tier | Notes & Known Quirks |
| :--- | :--- | :--- | :--- | :--- |
| **Germany NINA (`warnung.bund.de`)** | `https://warnung.bund.de/api31/{mowas,dwd,katwarn,lhp}/mapData.json` | `HAZARD` / `WEATHER` / `HYDRO` | `OPEN_COMMERCIAL` (DL-DE-BY-2.0) | Civil defense (MOWAS), severe weather (DWD), Katwarn, and flood warnings (LHP). |
| **Germany Autobahn Warnings** | `https://verkehr.autobahn.de/o/autobahn/{road}/services/warning` | `TRANSIT` | `OPEN_COMMERCIAL` (DL-DE-BY-2.0) | Live closures/warnings across 110 Autobahns. *(Note: federal `/webcam` endpoint returns empty arrays—do not enable.)* |
| **Austria (GeoSphere Austria / Pegelalarm / MeteoAlarm AT)** | `https://dataset.api.hub.geosphere.at/v1/...` + `MeteoAlarm AT` | `WEATHER` / `HYDRO` | `OPEN_COMMERCIAL` (CC BY 4.0) | To be probed & wired during Milestone 3 so all three DACH countries have native alerts & weather/hydro. |

### Global Physical & Aviation
| Feed | Endpoint | Domain | License Tier | Notes & Known Quirks |
| :--- | :--- | :--- | :--- | :--- |
| **USGS Earthquakes** | `https://earthquake.usgs.gov/earthquakes/feed/v1.0/summary/all_day.geojson` | `HAZARD` | `OPEN_COMMERCIAL` (US Public Domain) | Ultra-fast (~45ms), poll 60s. |
| **EMSC SeismicPortal** | `https://www.seismicportal.eu/fdsnws/event/1/query?format=json&limit=20` | `HAZARD` | `OPEN_COMMERCIAL` (CC BY 4.0) | Independent Euro-Med seismic corroboration. |
| **GDACS Global Disasters** | `https://www.gdacs.org/gdacsapi/api/events/geteventlist/SEARCH?eventlist=EQ;FL;TC;WF;VO;DR` | `HAZARD` | `OPEN_COMMERCIAL` (UN/EC Public) | **Quirk:** Must include `;`-delimited `eventlist` param or returns `400`. |
| **NASA EONET v3** | `https://eonet.gsfc.nasa.gov/api/v3/events` | `HAZARD` | `OPEN_COMMERCIAL` (US Public Domain) | Active global wildfires, storms, volcanoes. |
| **MET Norway LocationForecast 2.0** | `https://api.met.no/weatherapi/locationforecast/2.0/compact?lat=...&lon=...` | `WEATHER` | `OPEN_COMMERCIAL` (NLOD 2.0 / CC BY 4.0) | **Quirk:** Requires descriptive `User-Agent` header. |
| **adsb.lol v2** | `https://api.adsb.lol/v2/point/{lat}/{lon}/{nm}` & `/v2/mil` | `AVIATION` | `SHARE_ALIKE` (`ODbL-1.0`) | No CORS (server-side singleflight required); `/v2/point` can take ~10–12s so use generous timeout (`20s`) and `30–60s` interval. |
| **AviationWeather METAR / SIGMET** | `https://aviationweather.gov/api/data/{metar,sigmet}?format=json` | `AVIATION` | `OPEN_COMMERCIAL` (US Public Domain) | Airport weather (`LSZH`, `EDDF`, `LOWW`, `EGLL`, `LFPG`) & global airspace advisories. |

### Global Digital Grid (Non-Geographic Systemic)
| Feed | Endpoint | Domain | License Tier | Notes & Known Quirks |
| :--- | :--- | :--- | :--- | :--- |
| **CISA KEV Catalog** | `https://www.cisa.gov/sites/default/files/feeds/known_exploited_vulnerabilities.json` | `CYBER` | `OPEN_COMMERCIAL` (US Public Domain) | Authoritative actively-exploited CVE list; poll `15m`. |
| **CIRCL Vulnerability-Lookup / EUVD** | `https://vulnerability.circl.lu/api/last/20` | `CYBER` | `OPEN_COMMERCIAL` (AGPLv3 API) | Fast JSON for critical CVEs (e.g., high-CVSS PHP/infrastructure RCEs). |
| **FIRST EPSS** | `https://api.first.org/data/v1/epss?cve=...` | `CYBER` | `OPEN_COMMERCIAL` (Open Attribution) | 30-day exploitation probability to filter noise. |
| **CERT-EU Security Advisories** | `https://cert.europa.eu/publications/security-advisories-rss` | `CYBER` | `OPEN_COMMERCIAL` (EU Official) | Official European cybersecurity advisories RSS. |
| **Major Cloud Status Feeds** | Cloudflare, GitHub, OpenAI, GCP, Azure RSS | `CYBER` | `OPEN_COMMERCIAL` (Public Status) | Detects major outages affecting real-world infrastructure. |
| **Georgia Tech IODA Outages** | `https://api.ioda.inetintel.cc.gatech.edu/v2/outages/alerts?from={unix}&until={unix}` | `CYBER` | `ATTRIBUTION_OR_KEY` (Research Open) | **Quirk:** Must include `from` & `until` UNIX timestamps or returns `400`. |

---

## 2. Expansion Backlog (Easy 1-File Contributor Connectors)

Verified endpoints ready to add in Milestone 3+ without touching core code:
- **Live Public Webcams (via SSRF-safe allowlisted proxy):**
  - London TfL JamCams (`OGL v2.0`, JPEG + MP4)
  - Norway Statens vegvesen (`NLOD 2.0`, JPEG + live HLS `.m3u8`)
  - Finland Fintraffic Weathercams (`CC BY 4.0` — **requires `Accept-Encoding: gzip` + `Digitraffic-User` header or returns `406`**)
  - Iceland Vegagerðin (`CC BY 4.0`), US DelDOT (`720p HLS`), Caltrans, WSDOT, DriveBC
- **European & International Hubs:**
  - London TfL Line & Road Disruptions (`OGL v2.0`), UK EA Flood Monitoring (`OGL v3.0`)
  - Paris OpenData Circulation (`SHARE_ALIKE` `ODbL-1.0`), France Vigicrues (`Licence Ouverte 2.0`), Panoramax STAC (`SHARE_ALIKE` `CC BY-SA 4.0`)
  - Nepal BIPAD Portal (`bipadportal.gov.np/api/v1/{river,alert,incident}/` — verify explicit redistribution terms before commercial use)
  - FAA NAS Status & TFRs, GPSJAM daily H3 GNSS interference CSV, NOAA SWPC Space Weather, Finland Digitraffic Marine AIS.
- **Non-Commercial / Opt-In Only (`NON_COMMERCIAL`):**
  - `adsb.fi`, OpenSky Network (free tier), Open-Meteo (free tier), RainViewer (free tier).
