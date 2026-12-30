# Security: today's conditions per saved area

Covers `GET /areas/{id}/glance` and the Open-Meteo forecast and SNOTEL readings behind it (MEDI-135, MEDI-293, [ADR-0132](../architecture/adr/0132-area-glance-reads-the-saved-forecast.md), which supersedes [ADR-0072](../architecture/adr/0072-area-glance-small-open-meteo-request.md)'s small request). The saved areas themselves are in [saved-areas.md](saved-areas.md).

## Entry points

| Entry point                   | Who can reach it                                                          | Authn/authz                                                                       | Note                                                                                                                                    |
| ----------------------------- | ------------------------------------------------------------------------- | --------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /areas/{id}/glance`      | A signed-in, invited user                                                 | The sign-in middleware (ADR-0062); the user ID comes only from the verified token | Reads `users/{uid}/areas/{id}` only; another user's area answers 404, like a missing one                                                |
| Outbound: Open-Meteo forecast | The API, when the area's full forecast isn't cached or saved in Firestore | n/a (free tier, no key)                                                           | The forecast request alone, about 9 weighted calls, spent from the glance's quarter of the daily cap first; saved for 3 hours per point |
| Outbound: avalanche sources   | The API, on each glance                                                   | n/a                                                                               | The existing avalanche service and its cache (15 minutes per forecast)                                                                  |
| Outbound: SNOTEL (NRCS)       | The API, on each glance                                                   | n/a (public, no key)                                                              | The snowpack service behind `GET /snow/stations`: station list cached 24 hours, readings 1 hour                                         |

## Mitigations in place

- **No cross-user access.** The area is read with the token's user ID and the path's area ID only. An area ID that isn't 20 letters and digits is 404 without a Firestore call; the web server sends only plain IDs.
- **Bounded spend.** A forecast saved in Firestore in the last 3 hours (by the page, the digest or another instance) costs no call. Otherwise each Open-Meteo call spends from the glance's share of the `DailyBudget`, a quarter of the daily cap (`weather.GlanceCapShare`), before it is made, and from the whole cap too. One call per point at a time and a pause after a failure, as for every Open-Meteo cache. Past the share the weather part answers `daily_limit` and the forecast page keeps the rest of the cap. The glance never asks for chances (the ensemble).
- **Errors without personal data.** The handler logs errors without the user ID, the area name or its coordinates.
- **Untrusted answers on the web server.** The web server checks every field of the answer; an odd one counts as not loaded, and a danger level off the 1 to 5 scale is no level.
- **What reaches the browser (MEDI-318).** The Areas page's comparison table sorts in the browser, so the web server sends each checked glance to it as data, not only as markup: the signed-in user's own areas' numbers, problem names and station name, with no token or user ID. The browser still never calls the API (ADR-0032), and React renders every string as text.

## Open risks

| ID         | Risk                                                                                                                                                                                                                               | Severity | Status | Owner | Mitigation / next step                                                                |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------------------------------- |
| R-MEDI-135 | An invited user who reloads the dashboard in a loop costs one Firestore read and one avalanche cache check per area each time; Open-Meteo is protected by its cache                                                                | low      | open   | Andy  | The per-client rate limit owed before deploy (R3, R-MEDI-95)                          |
| R-MEDI-293 | Many areas at points nobody else opened can use the glance's quarter of the daily cap (about 220 full forecasts a day); their rows then show only avalanche danger until midnight UTC. The forecast page keeps the rest of the cap | low      | open   | Andy  | Raise the share or add a per-user count if the invite list grows past about 10 people |
