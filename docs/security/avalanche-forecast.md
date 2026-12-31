# Security: avalanche forecast route

Covers `GET /avalanche/forecast` on the Go API (MEDI-101, [ADR-0046](../architecture/adr/0046-avalanche-forecast-route.md)): `apps/api/cmd/api/avalanche.go`, `apps/api/internal/avalanche` and `apps/api/internal/providers/nac`.

## Entry points

| Entry point                           | Who can reach it                              | Authn/authz                    | Note                                                                                                                   |
| ------------------------------------- | --------------------------------------------- | ------------------------------ | ---------------------------------------------------------------------------------------------------------------------- |
| `GET /avalanche/forecast`             | Anyone who can reach the API (local only now) | None (the API has no auth yet) | Two numbers in; at most three outbound calls, all cached                                                               |
| Outbound calls to `api.avalanche.org` | Only the API process                          | HTTPS, no credentials          | Zone map, one zone's forecast and, when the map flags one, its warning; 15-second timeout; body caps of 16 MB and 2 MB |

## Mitigations in place

- Input is two floats, range-checked before any outbound call. The center and zone IDs and the warning product sent to avalanche.org come from its own zone map and go into the query with `url.Values`.
- avalanche.org's text is HTML from outside. The API rebuilds it with an allowlist: basic formatting tags with no attributes, and links only with an absolute `http` or `https` address (given `rel="noopener noreferrer nofollow"`). Scripts, styles, iframes, objects and SVG are removed with their content; event handlers and every other attribute are removed. Text is re-escaped. A client should still render it with its own sanitizer or as text.
- Caching bounds outbound calls: the zone map is fetched at most once an hour and each zone's forecast at most once every 15 minutes, never past its expiry time. A failure, or an answer with no current forecast, is kept for 1 minute, and requests that arrive together share one fetch. A warning's text, asked for only while the zone map flags the zone, follows the same rules. The forecast and warning caches hold at most 256 entries each.
- A source failure answers with one fixed message and code (`source_failed`); the cause goes only to the server log, and an error body is cut to 512 bytes before it is logged.
- Expiry is checked on the server, so a stale forecast never shows a current danger rating. A warning ends at its own expiry time.
- A warning avalanche.org names is shown even when its text can't be read or the answer is another product, so a failure never hides it (MEDI-165).

## Open risks

| ID         | Risk                                                                                                                                                                                                                                                 | Severity                 | Status | Owner | Mitigation / next step                              |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------ | ------ | ----- | --------------------------------------------------- |
| R-MEDI-101 | Asking for points in every zone still makes about 100 calls every 15 minutes, or every minute while avalanche.org fails, plus one per zone under a warning. Anyone who can reach the API can trigger this, and avalanche.org could block Medi for it | low (medium once public) | open   | Andy  | Covered by R3's rate limit before any public deploy |
