# Security: area history

Covers `GET /history` (MEDI-683, [ADR-0290](../architecture/adr/0290-area-history-route.md), [feature](../features/area-history.md)): `apps/api/cmd/api/history.go` and `apps/api/internal/history`. The zone outlines it reads are written by the digest command ([avalanche history](avalanche-history.md)).

## Entry points

| Entry point                                                                                             | Who can reach it            | Authn/authz                                                                                          | Note                                                                                     |
| ------------------------------------------------------------------------------------------------------- | --------------------------- | ---------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- |
| `GET /history`                                                                                          | Invited, signed-in accounts | The sign-in check and the per-account rate limit every route has ([signed-in API](signed-in-api.md)) | A point and two dates; the same answer for everyone                                      |
| Reads of `avalancheZoneTiles`, `avalancheForecasts`, `forecastRecords` and `summaryPoints` in Firestore | Only the API process        | The API's service account; `firestore.rules` deny every client                                       | Reads only, by ranges of document IDs                                                    |
| Outbound calls to the snow station networks                                                             | Only the API process        | As in [station history](station-history.md)                                                          | Cached there, under that service's caps. No avalanche center and no Open-Meteo is called |

## Mitigations in place

- The point is range-checked and `NaN` refused, the dates must parse and be in order, and the range is at most 250 days. All of this happens before any read.
- Document IDs are built from the rounded or whole-degree point, the parsed dates, and center and zone IDs that Medi stored. No other text from the caller goes into a query.
- The answer holds no user data. `forecastRecords` exist only for points someone saved, so a `weather` part tells a signed-in person that some account has saved a place within about 1 km (R-MEDI-683-2). `hasSummary` tells them on which days someone opened that area and a new summary was made. Neither says who.
- Texts from the centers are stored sanitised. Other names and codes are as the center gave them, so a page must escape them.
- An AI summary's text is never in the answer, and neither is Colorado's Regional Discussion, which only a few named accounts may read.
- An error answer names no store, host or path. The log line has no point and no account.
- A request has 20 seconds, 8 reads at a time and 1 MB a query.

## Open risks

| ID           | Risk                                                                                                                                                                                                                   | Severity | Status | Owner | Mitigation / next step                                                                                                                                                                                    |
| ------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-683   | One signed-in client that asks for seasons in a loop can use up the 50,000 days a UTC day each API process reads. History then fails for everyone until 00:00 UTC. It costs at most about $0.15 a day for each process | low      | open   | Andy  | The per-account rate limit slows it. Add a per-account share or a short cache if it happens                                                                                                               |
| R-MEDI-683-2 | A signed-in person can probe points and learn where some account saved an area, to about 1 km, since when, and on which days someone opened it (`hasSummary`)                                                          | low      | open   | Andy  | Accounts are invited friends. Shared places near a point are already offered to everyone (`GET /places/nearby`). If accounts open to strangers, answer `hasSummary` only for points the account has saved |
| R-MEDI-683-3 | The range queries and nested field selection are tested on a fake, because the build sandbox has no Firestore emulator. If Firestore refused one, the route would answer 503                                           | low      | open   | Andy  | Run `go test -tags integration ./internal/avalanchehistory/ ./internal/forecastcheck/ ./internal/summary/...` with the emulator once                                                                      |
