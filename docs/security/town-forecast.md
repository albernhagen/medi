# Security: town forecast route

Covers `GET /weather/town-forecast` in the Go API (MEDI-75): `apps/api/cmd/api/townforecast.go`, `apps/api/internal/weather/townforecast.go` and `apps/api/internal/providers/eccc`.

## Entry points

| Entry point                           | Who can reach it                              | Authn/authz                    | Note                                                                                       |
| ------------------------------------- | --------------------------------------------- | ------------------------------ | ------------------------------------------------------------------------------------------ |
| `GET /weather/town-forecast`          | Anyone who can reach the API (local only now) | None (the API has no auth yet) | Two numbers in; at most 5 outbound calls per new point (4 town boxes, 1 alert), all cached |
| Outbound calls to `api.weather.gc.ca` | Only the API process                          | HTTPS, no credentials          | 30-second timeout; 8 MB town and 2 MB alert body caps; 20,000 requests a UTC day           |

## Mitigations in place

- Latitude and longitude are range-checked, and `NaN` is refused, before any outbound call. A point outside Canada, decided offline from its time zone, makes no outbound call.
- The query string is built with `url.Values`; only formatted numbers go into it.
- A body over its cap fails instead of being cut short and decoded. An error body is read to at most 512 bytes and goes only to the server log.
- Caching bounds outbound calls: 1,000 points per cache; town forecast 15 minutes, alerts 5 minutes, a failure 1 minute. Requests that arrive together share one lookup. The client stops at 20,000 requests a UTC day, under the usage policy's 86,400.
- The town's link is kept only if it is HTTPS on `weather.gc.ca` or a subdomain; otherwise the API builds the weather.gc.ca link from the town's position. So a changed or hostile feed can't put a `javascript:` or other-site link in the answer.
- Forecast and alert text is returned unchanged, as the licence asks. It is untrusted plain text: a client must show it as text, never as HTML.
- Licence: the response carries the credit line and licence link, and claims no official status.

## Open risks

| ID          | Risk                                                                                                                                                                                                                    | Severity                 | Status | Owner | Mitigation / next step                                                                         |
| ----------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------ | ------ | ----- | ---------------------------------------------------------------------------------------------- |
| R-MEDI-75   | Each new Canadian point costs up to 5 Environment Canada calls, so a client sending many points uses up the 20,000 daily cap. Then every Canadian point answers `failed` until midnight UTC                             | low (medium once public) | open   | Andy  | Covered by R3's per-client rate limit before any public deploy                                 |
| R-MEDI-75-2 | The town forecast collection is marked experimental and its shape could change without notice. Shapes were built from a live check on 2026-12-25, not a recorded response, since the build sandbox can't reach the host | low                      | open   | Andy  | Record a live response as test data with an integration test; a shape change shows as `failed` |
