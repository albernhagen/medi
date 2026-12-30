# Security: forecast scores per area

Covers `GET /areas/{id}/forecast-scores` and the SNOTEL and Open-Meteo Previous Runs calls behind it (MEDI-345, [ADR-0160](../architecture/adr/0160-forecast-scores.md)). The saved areas themselves are in [saved-areas.md](saved-areas.md).

## Entry points

| Entry point                          | Who can reach it                               | Authn/authz                                                                       | Note                                                                                                    |
| ------------------------------------ | ---------------------------------------------- | --------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------- |
| `GET /areas/{id}/forecast-scores`    | A signed-in, invited user                      | The sign-in middleware (ADR-0062); the user ID comes only from the verified token | Reads `users/{uid}/areas/{id}` only; another user's area answers 404, like a missing one                |
| Outbound: Open-Meteo Previous Runs   | The API, once per station a day (6-hour cache) | n/a (free tier, no key)                                                           | One request of 10.6 weighted calls, spent from a tenth of the daily cap before it is made               |
| Outbound: SNOTEL (NRCS) PRCP element | The API, once per station a day (6-hour cache) | n/a (public, no key)                                                              | The station comes from the snowpack service's cached station list; the triplet is checked before a call |

## Mitigations in place

- **No cross-user access.** The area is read with the token's user ID and the path's area ID only, through the same `AreasService.Get` as the glance and summary routes.
- **Bounded spend.** Each Previous Runs request spends from its own share of the `DailyBudget` (a tenth of the cap, about 75 stations a day) and from the whole cap. Open-Meteo's daily-limit 429 stops every caller until midnight UTC; its minute or hour 429 pauses these calls. A request may span at most 70 days. Scores are cached per station and day, and a failure is remembered for a minute, so a loop of requests makes no more calls.
- **Bounded answers.** The Open-Meteo body is read through the client's existing size cap; SNOTEL's through its 1 MB data cap. Columns of the wrong length are dropped; implausible values (negative, over 30 inches) are left out.
- **Errors without personal data.** The handler logs errors without the user ID, the area name or its coordinates.

## Open risks

| ID         | Risk                                                                                                                                                                    | Severity | Status | Owner | Mitigation / next step                                      |
| ---------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ----------------------------------------------------------- |
| R-MEDI-345 | Areas near more than about 75 different stations in one day use up the scores' share; further stations answer `daily_limit` until midnight UTC. Forecasts keep the rest | low      | open   | Andy  | Raise `forecastScoresCapShare` or store scores in Firestore |
