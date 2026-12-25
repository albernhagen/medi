# Security: weather discussion route

Covers `GET /weather/discussion` in the Go API (MEDI-87): `apps/api/cmd/api/discussion.go`, `apps/api/internal/weather/discussion.go` and `apps/api/internal/providers/nws`.

## Entry points

| Entry point                         | Who can reach it                              | Authn/authz                    | Note                                                                 |
| ----------------------------------- | --------------------------------------------- | ------------------------------ | -------------------------------------------------------------------- |
| `GET /weather/discussion`           | Anyone who can reach the API (local only now) | None (the API has no auth yet) | Two numbers in; at most two outbound calls, both cached              |
| Outbound calls to `api.weather.gov` | Only the API process                          | HTTPS, no credentials          | Point lookup and one office's text; 30-second timeout; 2 MB body cap |

## Mitigations in place

- Latitude and longitude are range-checked, and `NaN` is refused, before any outbound call.
- The office id comes from NWS and must be 3 or 4 letters before it goes into a URL.
- Caching bounds outbound calls: an office, or "not covered", is kept for a day per point (at most 1,000 points), a text for 15 minutes per office (at most 200), and a failure for 1 minute. Requests that arrive together share one lookup.
- The text is returned exactly as NWS sent it. It is untrusted plain text: a client must show it as text, never as HTML.
- A failure answers with one fixed message and code. The cause goes only to the server log, with at most 512 bytes of an error body.

## Open risks

| ID        | Risk                                                                                                                                                                 | Severity                 | Status | Owner | Mitigation / next step                                         |
| --------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------ | ------ | ----- | -------------------------------------------------------------- |
| R-MEDI-87 | Each new point costs one NWS lookup, so a client that sends many different points sends NWS as many calls. NWS limits by address and User-Agent and could block Medi | low (medium once public) | open   | Andy  | Covered by R3's per-client rate limit before any public deploy |
