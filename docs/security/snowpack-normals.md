# Security: snowpack against normal

Covers `GET /snow/season` in the Go API (MEDI-473, British Columbia's stations from MEDI-474, Alberta's from MEDI-495): `apps/api/cmd/api/snowseason.go`, `apps/api/internal/snowpack` (`normals.go`, `season.go`, `snotelnormals.go`, `bcnormals.go`, `abstations.go`), the two calls in `apps/api/internal/providers/snotel`, the two daily snow water files in `apps/api/internal/providers/bcsnow` (`history.go`) and Alberta's station files in `apps/api/internal/providers/absnow` ([Alberta snow stations](absnow.md)).

## Entry points

| Entry point                              | Who can reach it         | Authn/authz                                                           | Note                                                                                                                                                    |
| ---------------------------------------- | ------------------------ | --------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /snow/season`                       | Signed-in, invited users | Firebase ID token for an invited email, the one middleware (ADR-0062) | Two numbers in; at most 12 outbound calls when nothing is cached (the station list, 5 small SNOTEL calls, 5 Alberta files, 1 record call)               |
| `GET /areas/{id}/glance` (MEDI-475)      | Signed-in, invited users | Same middleware; the caller's own saved area only                     | The summary call alone at the area's saved point, never the record call; the glance waits for it at most 4 seconds                                      |
| Outbound calls to `wcc.sc.egov.usda.gov` | Only the API process     | HTTPS, no credentials                                                 | 15-second timeout; 1 MB cap on the recent call and 4 MB on the record call; redirects off HTTPS refused                                                 |
| Outbound calls to `www.env.gov.bc.ca`    | Only the API process     | HTTPS, no credentials                                                 | For a point near British Columbia only: `SWDaily.csv` (1 MB cap, hourly) and `SW_DailyArchive.csv` (20 MB cap, daily)                                   |
| Outbound calls to `rivers.alberta.ca`    | Only the API process     | HTTPS, no credentials                                                 | For a point near Alberta only: one file a station, at most 5 stations an answer, 1 MB cap, hourly, 600 calls a day ([Alberta snow stations](absnow.md)) |

## Mitigations in place

- The route is on the `signedIn` group and behind the per-user rate limit; the every-route test fails if it answers without a token.
- Latitude and longitude are range-checked, and `NaN` is refused, before any outbound call. A point with no station in range makes no data call.
- The station triplet comes from the station list and the client refuses any that is not `<id>:<state>:SNTL`; element codes come from a fixed list. Query strings are built with `url.Values`.
- The record call's 4 MB cap is its own; every other SNOTEL call keeps its smaller cap. A body over its cap fails instead of being cut short and decoded.
- Memory is bounded: at most 100 computed season histories (about 13 seasons of daily values each, roughly 100 KB) and 1,000 station summaries. The raw record body is dropped once worked out.
- Caching bounds outbound calls: each station's summary at most once an hour, its record at most once every 6 hours, failures kept 1 minute, and requests that arrive together share one call.
- British Columbia's stations add no call per station: one cached pair of files serves every station, and the province's station list is the stations route's, cached a day. Those calls count against the province's daily cap of 300 per process ([British Columbia snow stations](bcsnow.md)). The 5-call limit applies to SNOTEL stations only.
- Alberta's stations cost one call each, so at most 5 are asked per answer, nearest first, under the adapter's own daily cap of 600; their past years ship in the binary and cost no call.
- When one network fails, its further stations are not asked and the other networks' still are, so a SNOTEL outage near the border is answered from a British Columbia station and the other way round, and an Alberta outage near Banff from a British Columbia or SNOTEL station in range; a failure is never reported as "no station".
- British Columbia's data is under the Open Government Licence - British Columbia: its answer's `source` names the Province of British Columbia and carries the licence's attribution statement. Alberta's answer names the Government of Alberta for the provisional readings and CanSWE, Government of Canada, for past years, with the Open Government Licence - Canada statement.
- A provider error goes only to the server log; the client gets `source_failed`. Station names are untrusted plain text that a client must show as text, never as HTML.

## Open risks

| ID           | Risk                                                                                                                                                                                                                 | Severity | Status | Owner | Mitigation / next step                                                      |
| ------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | --------------------------------------------------------------------------- |
| R-MEDI-473   | A signed-in client sweeping points can make one 1 MB record call per station every 6 hours, more when it cycles past the 100-entry cache. There is no daily cap on SNOTEL calls; AWDB publishes no rate limit        | low      | open   | Andy  | The per-user rate limit (60 a minute) bounds it; add a daily cap if abused  |
| R-MEDI-474   | The archive (5.8 MB, growing about 0.2 MB a year) is downloaded and parsed into memory once a day per process, about 4 seconds; a request that finds it cold waits for it. A failed refresh keeps the last good copy | low      | open   | Andy  | The 20 MB cap and the daily cap bound it; watch the file's size             |
| R-MEDI-474-2 | British Columbia's normals are worked out here, not published as data; the tests use made-up records shaped to the province's hand-checked values for 2026-12-28, because the build sandbox can't reach the source   | low      | open   | Andy  | Check Mount Revelstoke (68%, 32 years) against the live source after deploy |
| R-MEDI-473-2 | The multi-year record in the tests is made up in the shape of one live answer; a change in the source's shape shows as a 502 or missing days, not as wrong numbers                                                   | low      | open   | Andy  | Check the route against the live source after deploy                        |
