# Security: US weather warnings

Covers `GET /weather/alerts` in the Go API and the National Weather Service (NWS) warnings in the daily email and the AI summary's input (MEDI-584): `apps/api/cmd/api/weatheralerts.go`, `apps/api/internal/weather/alerts.go` and `apps/api/internal/providers/nws`.

## Entry points

| Entry point                                       | Who can reach it                           | Authn/authz                                        | Note                                                                                      |
| ------------------------------------------------- | ------------------------------------------ | -------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `GET /weather/alerts`                             | Signed-in, invited users                   | Firebase ID token (ADR-0062), per-user rate limit  | Two numbers in; at most one outbound call per new point, cached                           |
| Outbound calls to `api.weather.gov/alerts/active` | The API, the digest, `alerts`, `summarize` | HTTPS, no credentials; the User-Agent NWS asks for | 30-second timeout; 2 MB body cap; at most 20,000 alert requests a UTC day in each process |

## Mitigations in place

- Latitude and longitude are range-checked, and `NaN` is refused, before any outbound call. A point outside the US, decided offline, makes none. Only formatted numbers go into the URL.
- A failure never reads as "no warnings": a status other than 200, a body over the cap, another JSON shape, or an alert with no id or name is an error. The route answers 502 with one fixed message; the cause, with at most 512 bytes of an error body, goes only to the server log.
- NWS test and exercise messages are dropped, and can't cancel a real one.
- Names and texts are untrusted plain text. A client must show them as text, never as HTML. The email shows only titles, through `html/template`. The summary bundle marks both as untrusted, cuts them, and keeps them inside the prompt's data fence.
- `url` is built from the checked coordinates, not taken from the feed.
- At most 1,000 points are cached, for 5 minutes, and a failure for 1 minute. Requests that arrive together share one call.

## Open risks

| ID           | Risk                                                                                                                                                                                                               | Severity | Status | Owner | Mitigation / next step                                                                                        |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------- | ------ | ----- | ------------------------------------------------------------------------------------------------------------- |
| R-MEDI-584   | A signed-in user who asks about many points spends the day's 20,000 alert requests, or gets Medi's address blocked by NWS, which also serves the discussion. Warnings then answer "could not be read"              | low      | open   | Andy  | The per-user rate limit and the invite list bound it                                                          |
| R-MEDI-584-2 | The test data is made up in NWS's documented shape; the live feed was not reachable when this was built. A missing or renamed id, name or list fails the read, but a renamed end time or reference field would not | low      | open   | Andy  | Check one live answer against the test data; `internal/providers/nws/client_integration_test.go` asks for one |
