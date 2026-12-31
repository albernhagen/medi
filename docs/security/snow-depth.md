# Security: snow depth route

Covers `GET /snow/depth` in the Go API (MEDI-191): `apps/api/cmd/api/snowdepth.go`, `apps/api/internal/snowpack` and `apps/api/internal/providers/snotel`.

## Entry points

In short:

- **Entry point:** Measured snow depth (`GET /snow/depth`, ADR-0077)
- **Who can reach it:** Same as the Go API ([go-api.md](go-api.md))
- **Authn/authz:** Same as the Go API ([go-api.md](go-api.md))
- **Note:** Calls USDA SNOTEL (`wcc.sc.egov.usda.gov`) over HTTPS without a key; size caps and a cache but no daily cap (R-MEDI-191)

In detail:

| Entry point                              | Who can reach it         | Authn/authz                                                           | Note                                                                                           |
| ---------------------------------------- | ------------------------ | --------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| `GET /snow/depth`                        | Signed-in, invited users | Firebase ID token for an invited email, the one middleware (ADR-0062) | Two numbers in; at most 4 outbound calls when nothing is cached (the station list, 3 stations) |
| Outbound calls to `wcc.sc.egov.usda.gov` | Only the API process     | HTTPS, no credentials                                                 | 15-second timeout; 8 MB list and 1 MB data body caps; redirects off HTTPS refused              |

## Mitigations in place

- The route is on the `signedIn` group; the every-route test fails if it answers without a token.
- Latitude and longitude are range-checked, and `NaN` is refused, before any outbound call. A point with no station in range makes no data call.
- Query strings are built with `url.Values`. The station triplet sent to `/data` comes from the station list, and the client refuses any triplet that is not `<id>:<state>:SNTL`, so a changed feed can't add query parameters.
- The station page link is built by the API from a fixed HTTPS base and the escaped station number, never taken from the feed.
- A body over its cap fails instead of being cut short and decoded. An error body is read to at most 512 bytes and goes only to the server log.
- Caching bounds outbound calls: one station list a day (a failed refresh keeps the old list and retries after 10 minutes), each station's days at most once an hour, at most 1,000 entries, failures kept 1 minute. Requests that arrive together share one call. Points share the cache by station, so varying the decimals costs nothing.
- Values are numbers; station names are untrusted plain text that a client must show as text, never as HTML.
- The forecast page (MEDI-192) calls the route from the Next.js server only, for a US point only, and renders the station name as React text. It checks the answer again before drawing: the station link must be https on `wcc.sc.egov.usda.gov`, depths numbers from 0 to 1,000 or null, at most 60 days with no date skipped or repeated; anything else shows as "didn't load".

## Open risks

| ID           | Risk                                                                                                                                                                                                                         | Severity                 | Status | Owner | Mitigation / next step                                         |
| ------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------ | ------ | ----- | -------------------------------------------------------------- |
| R-MEDI-191   | Denial of service on the source: a signed-in client sweeping points across the West can make about one call per station an hour, about 900, with no daily cap. AWDB publishes no rate limit, so a block would fail the route | low (medium once public) | open   | Andy  | Covered by R3's per-client rate limit before any public deploy |
| R-MEDI-191-2 | The tests use made-up responses in the shape seen live on 2026-12-27; a shape change shows as a 502 or as missing days, not as wrong numbers                                                                                 | low                      | open   | Andy  | Run the integration tests (`-tags integration`) after a change |
