# Security: today's conditions per saved area

Covers `GET /areas/{id}/glance` and the small Open-Meteo snow and wind request behind it (MEDI-135, [ADR-0072](../architecture/adr/0072-area-glance-small-open-meteo-request.md)). The saved areas themselves are in [saved-areas.md](saved-areas.md).

## Entry points

| Entry point                   | Who can reach it                                    | Authn/authz                                                                       | Note                                                                                     |
| ----------------------------- | --------------------------------------------------- | --------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- |
| `GET /areas/{id}/glance`      | A signed-in, invited user                           | The sign-in middleware (ADR-0062); the user ID comes only from the verified token | Reads `users/{uid}/areas/{id}` only; another user's area answers 404, like a missing one |
| Outbound: Open-Meteo forecast | The API, when the area's full forecast isn't cached | n/a (free tier, no key)                                                           | 2 weighted calls, spent from the shared daily cap first; cached an hour per point        |
| Outbound: avalanche sources   | The API, on each glance                             | n/a                                                                               | The existing avalanche service and its cache (15 minutes per forecast)                   |

## Mitigations in place

- **No cross-user access.** The area is read with the token's user ID and the path's area ID only. An area ID that isn't 20 letters and digits is 404 without a Firestore call; the web server sends only plain IDs.
- **Bounded spend.** Each Open-Meteo call spends from the one `DailyBudget` before it is made and is cached for 3 hours per point (in memory and Firestore, ADR-0115), with one call per point at a time and a pause after a failure. A user's 25 areas cost at most 50 weighted calls every 3 hours (2 per small request, ADR-0109), and an area whose forecast is cached costs none.
- **Errors without personal data.** The handler logs errors without the user ID, the area name or its coordinates.
- **Untrusted answers on the web server.** The web server checks every field of the answer; an odd one counts as not loaded, and a danger level off the 1 to 5 scale is no level.

## Open risks

| ID         | Risk                                                                                                                                                                | Severity | Status | Owner | Mitigation / next step                                       |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------ |
| R-MEDI-135 | An invited user who reloads the dashboard in a loop costs one Firestore read and one avalanche cache check per area each time; Open-Meteo is protected by its cache | low      | open   | Andy  | The per-client rate limit owed before deploy (R3, R-MEDI-95) |
