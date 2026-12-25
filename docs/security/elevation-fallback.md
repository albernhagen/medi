# Security: elevation fallback

Covers the location service's fallback to Open-Meteo's elevation API when USGS fails (MEDI-132, [feature](../features/elevation-fallback.md), [ADR-0061](../architecture/adr/0061-open-meteo-elevation-fallback.md)).

## Entry points and trust boundaries

| Boundary                      | Who crosses it                                      | Authn/authz                                | Note                                                                                                                                    |
| ----------------------------- | --------------------------------------------------- | ------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------- |
| API to `api.open-meteo.com`   | The API, for a covered point whose USGS call failed | None; User-Agent from `MEDI_APP_USERAGENT` | Same host as the forecast. One weighted call each, from the shared daily budget. Body capped at 32 MB, error body at 4 KB, 30 s timeout |
| API to `epqs.nationalmap.gov` | The API, for every new point                        | None                                       | Timeout now 8 seconds, down from 30                                                                                                     |

No new route, secret or credential. `GET /weather/forecast` and `GET /location/forecast-point` gain one field, `elevationSource`, set by the API from a fixed list.

## Checks

- The answer is untrusted: it must be JSON with exactly one finite number, else it is a failure. `{"error":true,...}` is a failure even with a 200.
- Coverage is checked before the fallback: a point outside the US and Canada, or whose place lookup failed or named no country, never calls it.
- The web app accepts only `usgs` or `open-meteo` (missing means `usgs`); any other value rejects the whole answer.

## Open risks

| ID           | Risk                                                                                                                                                                                                                                                          | Severity | Status | Owner | Mitigation / next step                                                                                                                 |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | -------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-132   | While USGS is down, each new covered point spends 1 Open-Meteo call, and a failure is kept only 1 minute per point. Without a rate limit (R3), a client asking for endless new points can spend the shared daily budget and stop forecasts until midnight UTC | low      | open   | Andy  | The daily cap bounds the spend; the API's rate limit (R3) is the fix. A forecast already costs 35 per new point, so this adds under 3% |
| R-MEDI-132-2 | The fallback elevation comes from a 90 m grid and can be hundreds of feet off on steep ground, so the forecast is for a slightly different elevation than the user expects                                                                                    | low      | open   | Andy  | The page says "about" and names the source; the value is kept only 1 hour so USGS replaces it                                          |
