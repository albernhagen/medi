# Security: Avalanche Canada forecasts

Covers the outbound calls to Avalanche Canada behind `GET /avalanche/forecast` (MEDI-76, [ADR-0064](../architecture/adr/0064-avalanche-canada-second-avalanche-source.md)): `apps/api/internal/providers/avcan` and `apps/api/internal/avalanche/mapping_canada.go`.

## Entry points

| Entry point                                                                | Who can reach it     | Authn/authz           | Note                                                                                                  |
| -------------------------------------------------------------------------- | -------------------- | --------------------- | ----------------------------------------------------------------------------------------------------- |
| Outbound calls to `api.avalanche.ca`                                       | Only the API process | HTTPS, no credentials | One point's forecast; 15-second timeout; 2 MB body cap; no key                                        |
| Outbound calls to `api.avalanche.ca` for `GET /avalanche/zones` (MEDI-352) | Only the API process | HTTPS, no credentials | Every area's outline (4 MB cap) and forecast (8 MB cap); no input from the request; 15-second timeout |

The route itself is unchanged: it needs sign-in like every other route ([signed-in API](signed-in-api.md)).

## Mitigations in place

- The point goes to Avalanche Canada as two formatted floats in `url.Values`, after the range check.
- Every HTML field (highlights, summaries, problem comments, notifications, message) goes through the same allowlist sanitizer as avalanche.org's text. Travel advice is plain text and the page renders it as text. Links must be `http` or `https`.
- A 401, 403 or any other non-200 is a failure: logged with at most 512 bytes of its body, answered with the fixed `source_failed` code.
- The web server checks every new field's type and length before the page uses it.
- The zones route's two calls take nothing from the request, and one shared copy bounds them: at most one pair every 30 minutes while Avalanche Canada answers and one try a minute while it fails, whatever the number of users. See [avalanche zones](avalanche-zones.md).
- From the zone answers Medi keeps only names, ids, times, ratings and outlines. No forecast HTML is passed on by the zones route. A zone's link is kept only when it is `http` or `https`; otherwise it is Avalanche Canada's home page. Names are JSON text and a client must render them as text.
- When Avalanche Canada fails, the zones route still answers with the US zones and marks the Canadian source `failed`; the cause goes only to the server log.

## Open risks

| ID        | Risk                                                                                                                                                                                          | Severity | Status | Owner | Mitigation / next step                              |
| --------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | --------------------------------------------------- |
| R-MEDI-76 | Avalanche Canada is cached per point, not per zone, so a signed-in caller asking for many points makes one outbound call per point (the cache holds 1,024). Avalanche Canada could block Medi | low      | open   | Andy  | Covered by R3's rate limit before any public deploy |
