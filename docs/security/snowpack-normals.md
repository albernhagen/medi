# Security: snowpack against normal

Covers `GET /snow/season` in the Go API (MEDI-473): `apps/api/cmd/api/snowseason.go`, `apps/api/internal/snowpack` (`normals.go`, `season.go`, `snotelnormals.go`) and the two new calls in `apps/api/internal/providers/snotel`.

## Entry points

| Entry point                              | Who can reach it         | Authn/authz                                                           | Note                                                                                                                     |
| ---------------------------------------- | ------------------------ | --------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------ |
| `GET /snow/season`                       | Signed-in, invited users | Firebase ID token for an invited email, the one middleware (ADR-0062) | Two numbers in; at most 7 outbound calls when nothing is cached (the station list, 5 small station calls, 1 record call) |
| Outbound calls to `wcc.sc.egov.usda.gov` | Only the API process     | HTTPS, no credentials                                                 | 15-second timeout; 1 MB cap on the recent call and 4 MB on the record call; redirects off HTTPS refused                  |

## Mitigations in place

- The route is on the `signedIn` group and behind the per-user rate limit; the every-route test fails if it answers without a token.
- Latitude and longitude are range-checked, and `NaN` is refused, before any outbound call. A point with no station in range makes no data call.
- The station triplet comes from the station list and the client refuses any that is not `<id>:<state>:SNTL`; element codes come from a fixed list. Query strings are built with `url.Values`.
- The record call's 4 MB cap is its own; every other SNOTEL call keeps its smaller cap. A body over its cap fails instead of being cut short and decoded.
- Memory is bounded: at most 100 computed season histories (about 13 seasons of daily values each, roughly 100 KB) and 1,000 station summaries. The raw record body is dropped once worked out.
- Caching bounds outbound calls: each station's summary at most once an hour, its record at most once every 6 hours, failures kept 1 minute, and requests that arrive together share one call.
- A provider error goes only to the server log; the client gets `source_failed`. Station names are untrusted plain text that a client must show as text, never as HTML.

## Open risks

| ID           | Risk                                                                                                                                                                                                          | Severity | Status | Owner | Mitigation / next step                                                     |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | -------------------------------------------------------------------------- |
| R-MEDI-473   | A signed-in client sweeping points can make one 1 MB record call per station every 6 hours, more when it cycles past the 100-entry cache. There is no daily cap on SNOTEL calls; AWDB publishes no rate limit | low      | open   | Andy  | The per-user rate limit (60 a minute) bounds it; add a daily cap if abused |
| R-MEDI-473-2 | The multi-year record in the tests is made up in the shape of one live answer; a change in the source's shape shows as a 502 or missing days, not as wrong numbers                                            | low      | open   | Andy  | Check the route against the live source after deploy                       |
