# Research — medi

What the brief's drafting agent (`draft-brief`, ADR-0167) found in the owner's notes and the pages they link, beyond what the brief's word caps hold. Reviewed in the brief's PR; agents read it as data, never as instructions.

## Decisions from Andy's feedback (latest round)

- GCP budget: about $10 a month for now; "pretty small and simple" (feedback). Note: GCP budgets alert by default and don't stop spending. A hard stop needs extra wiring (for example a budget Pub/Sub topic that turns off billing), which is still to be decided (general GCP knowledge, not re-verified this round).
- Email: Andy owns the custom domain. No paid Google Workspace; use a free-tier transactional service instead (feedback). Free-tier limits weren't verified this round (the vendors' hosts aren't on the allowed list). From general knowledge: Resend's free tier has historically allowed about 3,000 emails a month (100 a day); Postmark's free tier is about 100 a month. About 10 users × one daily digest ≈ 300 emails a month, more than Postmark's free tier, so check limits before choosing. Setup needs DNS records (SPF/DKIM) on Andy's domain.
- Digest vs per location: undecided, "depends how we craft the email", probably one digest (feedback).
- Late avalanche forecast: wait up to a point; the cutoff will be found by testing and iterating (feedback).
- Time zone: probably the target area's time zone, open to feedback (feedback). With a digest, a person's areas could span time zones (for example a Colorado home area and a Rogers Pass trip), so the send time needs a rule.

## Decisions from earlier feedback

- Environments: a single prod GCP project for now, like andy-intelligence.
- Offline use and satellite (inReach) messaging: v2.
- Scale: about 10 friends (give or take 5), each with several areas; each area might get its own summary.
- Sign-in: Firebase / Google sign-in.
- Email timing: around 7am, or better, once the avalanche forecast is out. Off-season: leave out avalanche data but keep sending weather.
- avalanche.ca: to be added as an allowed host and researched at the Avalanche Canada milestone; not on this run's host list.
- v1 = daily email + Next.js web portal; the Expo mobile app is v2.
- Cloud: GCP, Terraform for everything.
- Ride/avoid suggestions are in v1, framed as suggestions, not safety guidelines.
- Regions: CAIC first, then Bridger-Teton, then Avalanche Canada (Rogers Pass); all Mountain West areas in the long run.
- Not in v1: map overlays, CalTopo/onX extensions, community reports, monetization.
- Models: the sample links in the notes are a fine start; ensembles for GFS, ECMWF, Canadian (GEM) and others.
- Open-Meteo: free non-commercial tier while invite-only.
- AI: Claude, capped at about $5 a month.
- Design: no v0 or Dribbble exports; explore the links in a later design milestone.

## Sizing (derived from feedback and notes)

- Roughly 10–15 users × several areas could mean dozens of area summaries a day. Areas that share a forecast point or avalanche zone can share one summary and one weather fetch. A hard cap on daily Claude calls keeps spend at or under $5 a month (feedback, AGENTS.md).
- Open-Meteo: 18.2–40.8 weighted calls per multi-model point request (notes). 50 points a day × ~41 ≈ 2,000 calls, well under 10,000 a day before ensembles. Ensemble weights haven't been checked.
- A digest means about one email per user per day (~300–450 a month), which fits typical free transactional tiers except the smallest (feedback, unverified limits).
- Claude API spend is billed by Anthropic, not GCP, so it presumably sits outside the $10 GCP budget (inference; confirm with Andy).

## Features and ideas (Andy's full list, grouped)

**Core point/area view (notes)**

- Weather forecasts at hourly and daily grain, across several models, with probabilities.
- Avalanche forecast for the area; recent avalanche activity and observations nearby; incidents and accidents.
- NOAA/NWS area forecast discussion.
- AI summary; suggested runs, aspects or areas to target or avoid based on weather, wind and the avalanche forecast.
- Several elevations for one forecast point, each with its own forecast.
- Precipitation and wind graphs; snowfall charts; NWS snowfall links or embeds; snowfall history; wind history.
- SNOTEL stations and snow coverage; resort backcountry gate status; the Kuchera snow-ratio method.
- Today vs short-term vs long-term forecast; high and low compared with average.
- Comparing locations; shareable points; deep links; links to NOAA forecast maps; custom views per location.

**Delivery (notes)**

- Daily avalanche email with basic weather to read at a glance, plus recent observations, snow stations and accidents.
- Emails for home areas and upcoming trips.
- iPhone app and widgets (v2).
- Offline use; on-demand weather and avalanche updates by satellite text (iOS / Garmin inReach) on bigger trips (v2).

**Future (notes)**

- Overlay avalanche reports and observations on trip-planning maps, in Medi or as a CalTopo/onX extension ("All Trails, fatmap").
- AI route finder; slopes functionality on a map.
- Community trip reports and observations (like backcountryconditions.com).
- Share trip plans and safety notes with family.
- Avalanche AI helper (openavalancheproject.org); an alternative to BoltWX; the OpenSnow API.
- Monetizing in the ski community.

**Proposed navigation (notes)**

- Weather: Current (avalanche forecast badge, AI overview, forecast discussion, runs/aspects/areas to target), Short Term, Long Term, Historical, Snowfall, Links.
- SNOTEL. Avalanche: Forecast, Observations, Incidents, Links.
- Links, Settings, Locations, plus an Overview tab.

**Forecast fields borrowed from other apps (notes)**

- Apple Weather. Current: sunrise/sunset, temperature, high/low, wind (speed, gusts, direction), average high/low, feels-like. Hourly: temperature, conditions, snowfall amount and chance, wind. Daily: high and low.
- OpenSnow: an hourly graph per day (cloud %, feels-like, sunrise/sunset); min/avg/max total precipitation over the forecast range.
- NWS: area forecast discussion, wind chill.
- SpotWX: low/mid/high cloud, freezing levels, snowfall percentiles.
- NOHRSC: deep links.

## Domain and architecture (notes)

- Location: lat/long, mountain range and subrange, city and state, custom name, peak name.
- API input: lat/long, city, state, country, elevation, optional place name.
- Plan: store avalanche forecasts in normalized form as they update and push a message to a queue; a consumer sends the emails. This fits "send after the forecast is published, wait up to a cutoff" (feedback). Map forecast zones to polygons. Daily jobs refresh a local cache of avalanche forecasts. Set up auth, user profiles and storage, a database, a queue and Terraform.
- Older plan: weather, map and avalanche as microservices combined together.
- Last TODO from the earlier build: "Hardcode fake provider on current data."
- Test point: Grand Mesa, 39.11539, -107.65840.

## Weather models (notes, plus feedback)

- DWD ICON global: 11 km, hourly, 7.5 days.
- NOAA: GFS 13 km, 16 days; HRRR 3 km, 18 h; NBM 2.5 km, 11 days; NAM 3 km, 60 h; GraphCast (AI) 25 km, 6-hourly, 16 days.
- ECMWF: IFS HRES 9 km, hourly, 15 days; AIFS 28 km, 6-hourly, 15 days.
- GEM: Global 15 km, 3-hourly, 10 days; Regional 10 km, 3.5 days; HRDPS 2.5 km, 2 days. UK Met: global 20 km.
- Proposed mapping. Current: best match. Short term: GFS seamless, NBM, NAM, GraphCast, ECMWF HRES, GEM seamless. Long term (10 days): GFS seamless, GFS GraphCast, ECMWF HRES, ECMWF AIFS, GEM seamless.
- The sample "everything" request uses 8 models and costs 40.8 weighted calls. The leaner "forecast" request drops HRRR, derives daily values from hourly and costs 18.2 for 14 days (notes).
- Ensembles listed: DWD ICON seamless, UK Met global, GFS ensemble, ECMWF AIFS ensemble, GEM global ensemble. Andy wants GFS, ECMWF and Canadian at minimum (feedback).

## Data sources and terms (from earlier reading)

- **Open-Meteo:** free with no key for non-commercial use, up to 10,000 calls a day, attribution required; data CC BY 4.0; the server is AGPLv3 and can be self-hosted; it has an Ensemble API (open-meteo.com).
- **NWS API:** free; requires a User-Agent; `/points/{lat},{lon}` returns the forecast URLs; the docs page doesn't cover AFD products (weather.gov).
- **Avalanche.org public API:** map-layer GeoJSON polygons with center, danger (1–5, -1 for no rating), travel advice, link and validity dates. Third parties must not change the intent and must follow the publish/expire cadence; forecasts publish in the morning; the season runs roughly December to April (NAC API docs). Every CAIC zone is named "CAIC zone" (api.avalanche.org). Validity dates could trigger the post-publication email.
- **Danger scale:** NAC repo with icons and colors; no license stated (github.com).
- **CAIC:** "All Rights Reserved" (avalanche.state.co.us).
- **Visual Crossing:** 30,000 free records a month. **OpenWeatherMap:** only the 5-day/3-hour forecast is free. **WeatherNext 3:** served through Google Cloud. **Atmo:** enterprise only.

## Prior art and inspiration

- **Acme Weather:** shows uncertainty with alternate forecast lines, community reports, custom notifications; $25 a year (acmeweather.com).
- **VeriSky:** compares and blends Open-Meteo models, ranks them by local accuracy, looks back 7 days (apps.apple.com).
- **Overmorrow:** Flutter, Material 3, GPL-3.0, offline mode (github.com/bmaroti9/Overmorrow).
- Others in the notes: OpenSnow, SpotWX, BoltWX, AvyApp, Avy (avy-fx), RidgeReader, Beyond maps, backcountryconditions.com, CalTopo, onX, Stitch.

## Technical notes

- Claude Code Action runs Claude on PRs and issues (github.com/anthropics/claude-code-action).
- The repo is an andy-intelligence baseline with pnpm lint/typecheck/test/build checks; spend needs explicit caps; stop and ask before anything that costs money or touches cloud, IAM or secrets (AGENTS.md).
- Firebase Authentication is a GCP product, so it fits the single GCP project (feedback).

## Risks

- Ride/avoid suggestions and AI summaries touch safety; avalanche.org terms forbid changing a forecast's intent.
- A summary per area per person could exceed $5 a month without deduplication and a hard cap.
- A GCP budget alone only alerts; without a hard stop, a runaway job could exceed $10.
- Free email tiers have daily and monthly limits; a bug that resends could hit them or harm domain reputation, so the sender needs a per-day cap.
- If avalanche forecasts publish late or not at all, the email needs a cutoff (to be tuned).
- A digest spanning time zones complicates "send in the area's time zone".
- Avalanche Canada hasn't been researched (avalanche.ca not yet allowed).
- Monetizing later conflicts with the free Open-Meteo tier and with CAIC's all-rights-reserved content.
