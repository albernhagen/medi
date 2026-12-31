# Security: snow stations route

Covers `GET /snow/stations` in the Go API (MEDI-285): `apps/api/cmd/api/snowstations.go`, `apps/api/internal/snowpack/stations.go` and the `GetDailyData` call in `apps/api/internal/providers/snotel`. It reuses the source, client and station list of `GET /snow/depth` ([snow depth](snow-depth.md)).

## Entry points

In short:

- **Entry point:** Nearby snow stations (`GET /snow/stations`, MEDI-285)
- **Who can reach it:** Same as the Go API ([go-api.md](go-api.md))
- **Authn/authz:** Same as the Go API ([go-api.md](go-api.md))
- **Note:** Calls USDA SNOTEL (`wcc.sc.egov.usda.gov`) over HTTPS without a key, sharing the snow depth route's client and station list; size caps and a cache but no daily cap (R-MEDI-285)

In detail:

| Entry point                              | Who can reach it         | Authn/authz                                                           | Note                                                                                                 |
| ---------------------------------------- | ------------------------ | --------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------- |
| `GET /snow/stations`                     | Signed-in, invited users | Firebase ID token for an invited email, the one middleware (ADR-0062) | Two numbers in; at most 4 outbound calls when nothing is cached (the station list, 3 stations)       |
| Outbound calls to `wcc.sc.egov.usda.gov` | Only the API process     | HTTPS, no credentials                                                 | Same client as `GET /snow/depth`: 15-second timeout, 1 MB data body cap, redirects off HTTPS refused |

## Mitigations in place

- The route is on the `signedIn` group, behind the per-user rate limit; the every-route test fails if it answers without a token.
- Latitude and longitude are range-checked, and `NaN` is refused, before any outbound call. A point with no station in range makes no data call.
- The client refuses any triplet that is not `<id>:<state>:SNTL` and any element but `SNWD`, `WTEQ` and `TOBS`, so neither a changed feed nor a later caller can add query parameters.
- The station list is the one cached for `GET /snow/depth`, so the new route adds no list calls. Each station's readings are fetched at most once an hour, at most 1,000 entries, failures kept 1 minute; requests that arrive together share one call.
- The provider's error text goes only to the server log; the caller gets `source_failed`.
- Values are numbers; station names are untrusted plain text that a client must show as text, never as HTML. The station link is built from a fixed HTTPS base and the escaped station number.

## The map route (MEDI-810)

`GET /snow/stations/map` (`apps/api/cmd/api/snowstationsmap.go`, `apps/api/internal/snowpack/mapstations.go`) answers every station within 50 miles ([feature](../features/snow-stations-map.md)).

- **Who can reach it:** signed-in, invited users, behind the per-user rate limit, like the table's route.
- **Outbound calls:** one `GET /data` for up to 60 SNOTEL stations (2 MB body cap), and the cached British Columbia files near the province, under that client's own daily cap.
- **Bounds:** the answer is cached for 1 hour per set of stations, at most 200 sets, and one API process makes at most 1,000 readings calls in a UTC day ([R-MEDI-810](risks/R-MEDI-810.md)).
- **Input:** two range-checked numbers. A station whose triplet the client would refuse is left out, so one odd entry in the station list can't fail the whole request.

## Open risks

| ID           | Risk                                                                                                                                                                                                               | Severity                 | Status | Owner | Mitigation / next step                                                                         |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------ | ------ | ----- | ---------------------------------------------------------------------------------------------- |
| R-MEDI-285   | A signed-in client sweeping points across the West can make about one readings call per station an hour, about 900, on top of R-MEDI-191's depth calls, with no daily cap. A block by the source fails both routes | low (medium once public) | open   | Andy  | The per-user rate limit (120 a minute) bounds one user; add a daily cap before a public deploy |
| R-MEDI-285-2 | The tests use hand-written samples in the live shape, because the build sandbox can't reach the source; a shape change shows as a 502 or as null values, not as wrong numbers                                      | low                      | open   | Andy  | Run the integration tests (`-tags integration`) and refresh the samples from what they log     |
