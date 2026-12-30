Every weather, avalanche, location and AI call comes from the Go code in `apps/api` (the API and its commands) over HTTPS. Weather, avalanche and location requests carry a User-Agent set from `MEDI_APP_USERAGENT` (a contact URL). Every answer is treated as untrusted input. The browser never calls them.

**From the browser.** Every page sends a content security policy (the browser rule for which hosts a page may load from) that allows only Medi itself and three outside hosts ([ADR-0169](adr/0169-content-security-policy.md), [ADR-0180](adr/0180-terrain-tiles-host.md), [security](../security/content-security-policy.md)):

- **OpenFreeMap** (`tiles.openfreemap.org`): map tiles, sprites and map fonts for the Areas page map (MEDI-304). It learns the viewer's IP address and the map area viewed, never the account or area names.
- **Terrain Tiles on AWS** (`elevation-tiles-prod.s3.amazonaws.com`): elevation tiles (PNG, "terrarium" encoding) for the Areas map's shaded terrain (MEDI-516, ADR-0180). No key. Like OpenFreeMap, it learns only the viewer's IP address and the tile addresses in view.
- **Google sign-in** (`accounts.google.com`): only as the place the Google button's form is redirected to (ADR-0095). The browser loads nothing from it under Medi's policy.

- **Open-Meteo** (forecast, ensemble and elevation): weather from several models, ensemble probabilities, a smaller snow and gust request for the dashboard, and elevation when USGS fails. Free non-commercial tier with attribution, under a daily cap of weighted calls (default 8,000 of 10,000).
- **USGS:** elevation for a point (8-second timeout).
- **OpenStreetMap Nominatim:** place name and country code, which decides US or Canada coverage.
- **Photon** (`photon.komoot.io`, run by Komoot over OpenStreetMap data): place search by name for `GET /places/search`. Free, no key. Each normalised query is cached for 24 hours (at most 1,000), requests time out after 3 seconds, and the per-user rate limit applies (ADR-0114).
- **NWS:** the forecast discussion for US points. NWS requires a User-Agent.
- **Environment Canada** (`api.weather.gc.ca`): town forecast and alerts for Canadian points.
- **avalanche.org:** avalanche forecasts for US points, following its publish and expiry times.
- **Avalanche Canada:** avalanche forecasts and public reports for Canadian points.
- **CAIC** (`avalanche.state.co.us`): the Regional Discussion, for a few accounts Andy names (ADR-0144). It is checked against robots.txt and tried at most once an hour.
- **USDA NRCS SNOTEL** (`wcc.sc.egov.usda.gov`): measured snow depth at the nearest station (ADR-0077). The digest job also asks it, once a day after the emails, for each station's daily snow water equivalent (WTEQ) and gauge precipitation (PREC) near the saved areas: the station list plus batches of up to 25 stations, at most 10 calls a run by default (`-awdb-cap`), 15-second timeout, 2 MB body cap (ADR-0148).
- **Province of British Columbia snow stations** (`www.env.gov.bc.ca`, `openmaps.gov.bc.ca`): the Automated Snow Weather Stations' list and four hourly CSV files (snow water, snow depth, cumulative precipitation, air temperature), for points near British Columbia in `GET /snow/stations` (ADR-0174). No key. Open Government Licence - British Columbia: every use credits "Contains information licensed under the Open Government Licence - British Columbia". Each file at most once an hour and the list once a day, at most 300 calls a UTC day per process across both hosts, 20-second timeout, 8 MB and 1 MB body caps, redirects off HTTPS refused (ADR-0176).
- **Claude Messages API** (Anthropic): AI condition summaries, through the `Summarizer` port, with no tools, a `max_tokens` cap, a 30-second timeout, one retry and at most 40 requests a day. Default model `claude-haiku-5-5`. Called by `GET /areas/{id}/summary` and the `summarize` command.
- **Google Firebase:** Firebase Auth for sign-in, Google's signing keys to check ID tokens, and Firestore for stored data. On the deployed site the web server will also trade Google's sign-in code with Google and Firebase (ADR-0095). Only the emulators have been used so far.

**Planned for the first deploy (M8):** one GCP project in `us-central1` with Cloud Run, Secret Manager, a $10 monthly budget with alerts, and a Cloud Storage bucket for Terraform state ([runbook](../runbooks/first-deploy.md)). Real email will go through Resend on its free tier, at most 50 a day; the sender is built but not used yet (ADR-0088). Nothing runs in GCP yet, and today email goes only to Mailpit, a local test inbox.
