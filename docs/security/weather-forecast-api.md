# Security: weather forecast route

Covers `GET /weather/forecast` in the Go API (MEDI-86): `apps/api/cmd/api/weather.go`. It reads the point from the location service and the forecast from the weather service, which calls Open-Meteo through the caching client and daily cap ([ADR-0048](../architecture/adr/0048-open-meteo-cache-and-daily-call-cap.md)).

## Entry points

| Entry point             | Who can reach it                         | Authn/authz                  | Note                                                                                          |
| ----------------------- | ---------------------------------------- | ---------------------------- | --------------------------------------------------------------------------------------------- |
| `GET /weather/forecast` | Signed-in, invited users (since MEDI-95) | Firebase ID token (ADR-0062) | Two query numbers; each call can make a USGS, an OpenStreetMap and a weighted Open-Meteo call |

## Mitigations in place

- Latitude and longitude must both be present and parse as numbers; the location service rejects anything outside -90 to 90 and -180 to 180 with 400 before any outbound call.
- Points outside the US and Canada stop after the reverse lookup with 404 `not_covered`; no Open-Meteo call is made.
- Open-Meteo calls go only through the caching client: a point within about 1 km and the same elevation asked again within an hour reuses the answer, and calls stop at the daily cap (`MEDI_OPENMETEO_DAILYCAP`, default 8,000 weighted calls). Past the cap the route answers 503 `daily_limit` with a `Retry-After` time.
- Error bodies are fixed sentences. Provider text, URLs and Go error strings go only to the server log, never to the client.
- The response is built from typed domain values (numbers and fixed strings); no provider text is passed through except the place names from OpenStreetMap, which a client must escape like any text.

## Open risks

| ID        | Risk                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   | Severity                  | Status | Owner | Mitigation / next step                                                                                                                                    |
| --------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------- | ------ | ----- | --------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-86 | 2026-12-28: the route now needs sign-in, each user is limited to 60 requests a minute and point lookups are cached for 30 days, so "anyone" below is now any invited user. Anyone who can reach the API can spend Open-Meteo calls, up to the daily cap. A new point costs 25 weighted calls (35 before MEDI-74 dropped two models), so about 320 distinct points use up the default 8,000 cap; after that every user gets 503 until midnight UTC. Each call also makes two uncached USGS and OpenStreetMap calls (R3) | medium (high once public) | open   | Andy  | Keep the API private until it sits behind the portal's sign-in (R2); add a per-client rate limit and cache the point lookup before any public deploy (R3) |
