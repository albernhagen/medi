# Security: the Go API and its outbound calls

Covers the Go API as a whole (`apps/api`) and what it calls. Each route has its own file in this folder; a new one adds its entry points and risks there, not here.

## The API

- **Entry point:** Go API (`apps/api`, ADR-0006)
- **Who can reach it:** Private Cloud Run service, called only by the web service (ADR-0085); locally binds `:8080` on all interfaces
- **Authn/authz:** Every route but `GET /health`, `GET /ping` and the ones that connect Claude (ADR-0333, `mcp-sign-in.md`) needs a Firebase ID token for an invited email, checked by one middleware (ADR-0062, `signed-in-api.md`); `GET /swagger/*` only when local, without a token
- **Notes:**
  - Per-user rate limit of 140 requests a minute after sign-in, in memory (R-MEDI-199 in `rate-limit.md`)
  - Unsigned requests are not limited (R-MEDI-199-3)
  - `/weather/forecast` and `/weather/probabilities` spend Open-Meteo calls up to one shared daily cap, and probabilities at most half of it (R-MEDI-86 in `weather-forecast-api.md`, R-MEDI-89 in `weather-probabilities.md`)
  - Avalanche route: `avalanche-forecast.md`
  - CAIC Regional Discussion, the text for at most 3 accounts, named in a setting or turned on by the owner (ADR-0144, ADR-0239): `caic-regional-discussion.md`
  - Discussion route: `weather-discussion.md`
  - Town forecast route: `town-forecast.md`
  - Invite list in Firestore, read on each signed-in request and fail closed, and changed only by the account `MEDI_OWNEREMAIL` names (ADR-0149): `invites.md`
  - Saved areas, each user's own, at most 25, written by the API: `saved-areas.md`
  - Today's conditions per saved area, at most 1 weighted Open-Meteo call per area an hour: `area-glance.md`

## Outbound calls

- **Entry point:** API outbound calls (`apps/api`)
- **Who can reach it:** The API process, to USGS, OpenStreetMap Nominatim, avalanche.org, Open-Meteo (forecast, ensemble and elevation), NWS, Environment Canada (`api.weather.gc.ca`) CAIC (`avalanche.state.co.us`, for at most 3 accounts, and `api.avalanche.state.co.us`, for the stored avalanches) and Photon (`photon.komoot.io`, place search)
- **Authn/authz:** HTTPS, no credentials; User-Agent from `MEDI_APP_USERAGENT` (a contact URL)
- **Notes:**
  - Responses untrusted
  - avalanche.org has a timeout, size caps and a cache
  - Open-Meteo has size caps, a cache and a daily cap
  - NWS has size caps and a cache
  - Environment Canada has size caps, a cache and a daily cap
  - CAIC has size caps, a cache, at most one try an hour and stops for a day on a refusal or robots.txt rule (R-MEDI-84 in `caic-regional-discussion.md`)
  - USGS and Nominatim have a cache but no size caps or daily cap yet (R3, R6)
  - Notifications go to browser makers' push servers, signed with Medi's own key, at addresses browsers send us ([phone-notifications.md](phone-notifications.md))
  - USGS times out after 8 seconds, then Open-Meteo elevation is asked within its daily cap (R-MEDI-132). Every call times out after 30 seconds or less

## Third-party data

- **Entry point:** Third-party data (planned)
- **Who can reach it:** Open-Meteo, NWS, Environment Canada, avalanche.org, Avalanche Canada (public reports are strangers' text), USGS, OpenStreetMap
- **Authn/authz:** Outbound only; responses are untrusted input
- **Note:** Validate and bound responses before use

## Open risks

| ID  | Risk                                                                                                                                                                                                                                                                          | Severity                  | Status | Owner | Mitigation / next step                                                                                 |
| --- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------- | ------ | ----- | ------------------------------------------------------------------------------------------------------ |
| R3  | Go API has sign-in and a per-user rate limit (MEDI-199), but no per-client limit before sign-in; each new point on `/location/forecast-point` makes two third-party calls (USGS, Nominatim; repeats are cached for 30 days), so a public deploy lets anyone get our IP banned | medium (high once public) | open   | Andy  | Put behind the portal session; add per-client rate limit, response size caps and a cache before deploy |
| R6  | Third-party responses are trusted: USGS and Nominatim error bodies are read unbounded and logged                                                                                                                                                                              | low                       | open   | Andy  | Validate and bound responses; `url.PathEscape` path parts; cap `io.ReadAll` (see Third-party data row) |
