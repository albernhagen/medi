# Security: town forecast route

Covers `GET /weather/town-forecast` in the Go API (MEDI-75): `apps/api/cmd/api/townforecast.go`, `apps/api/internal/weather/townforecast.go` and `apps/api/internal/providers/eccc`.

## Entry points

| Entry point                           | Who can reach it                              | Authn/authz                    | Note                                                                                                   |
| ------------------------------------- | --------------------------------------------- | ------------------------------ | ------------------------------------------------------------------------------------------------------ |
| `GET /weather/town-forecast`          | Anyone who can reach the API (local only now) | None (the API has no auth yet) | Two numbers in; at most 5 outbound calls per new 0.1-degree cell (4 town boxes, 1 alert), all cached   |
| Outbound calls to `api.weather.gc.ca` | Only the API process                          | HTTPS, no credentials          | 30-second timeout; 8 MB town and 2 MB alert body caps; 14,000 town and 14,000 alert requests a UTC day |

## Mitigations in place

- Latitude and longitude are range-checked, and `NaN` is refused, before any outbound call. A point outside Canada, decided offline from its time zone, makes no outbound call.
- An answer the API cut short (more features matched than sent) fails, so a missing alert never looks like no alert.
- The query string is built with `url.Values`; only formatted numbers go into it.
- A body over its cap fails instead of being cut short and decoded. An error body is read to at most 512 bytes and goes only to the server log.
- Caching bounds outbound calls: points in the same 0.1-degree cell (about 11 by 7 km) share them, so varying the decimals costs nothing; 1,000 cells per cache; town forecast 15 minutes, alerts 5 minutes, a failure 1 minute. Requests that arrive together share one lookup. The client stops at 14,000 town and 14,000 alert requests a UTC day per API instance, so up to 3 instances send at most 84,000, under the usage policy's 86,400 (ADR-0140). When the town calls run out, alerts still answer.
- The town's link is kept only if it is HTTPS on `weather.gc.ca` or a subdomain; otherwise the API builds the weather.gc.ca link from the town's position. So a changed or hostile feed can't put a `javascript:` or other-site link in the answer.
- Forecast and alert text is returned unchanged, as the licence asks. It is untrusted plain text: a client must show it as text, never as HTML.
- Licence: the response carries the credit line and licence link, and claims no official status.

## On the web page (MEDI-120)

The Next.js server calls the route and renders the answer into `/forecast` (`apps/web/lib/medi-api-client.ts`, `apps/web/app/forecast/town.tsx`). The browser never calls the API.

- The call is made once per page view, with a 15-second timeout, for a point the forecast says is in Canada. When the forecast failed or named no country, it is also made for a point NWS says it doesn't cover, so a warning isn't lost. A US point never calls it. The API answers a point in neither country without an outbound call.
- The answer is checked before use, part by part: the town's link must be https on `weather.gc.ca`, the Mountain Weather Forecast's https on `www.avalanche.ca`; at most 40 periods and 50 alerts, each text at most 50,000 characters. An odd town part shows as "didn't load"; an odd alert list shows as "couldn't check", never as no alerts.
- Forecast and alert text is rendered only as React text children, never as HTML, so markup in it is escaped. No `dangerouslySetInnerHTML`.
- The credit line and licence link are fixed in the web code, not taken from the answer, so the API can't change what the page claims about the source.

## Open risks

| ID          | Risk                                                                                                                                                                                                                                                                                                      | Severity                 | Status | Owner | Mitigation / next step                                                                         |
| ----------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------ | ------ | ----- | ---------------------------------------------------------------------------------------------- |
| R-MEDI-75   | Denial of service: a new 0.1-degree cell costs up to 4 town calls and 1 alert call, so a client sweeping about 3,500 cells far from any town uses up the 14,000 town calls, and 14,000 cells use up the alert calls. Then that part answers `failed` for every cell that is not cached until midnight UTC | low (medium once public) | open   | Andy  | Covered by R3's per-client rate limit before any public deploy                                 |
| R-MEDI-75-2 | The town forecast collection is marked experimental and its shape could change without notice. The tests use made-up responses in the live shape; the route was checked against the live API on 2026-12-25                                                                                                | low                      | open   | Andy  | Record a live response as test data with an integration test; a shape change shows as `failed` |
