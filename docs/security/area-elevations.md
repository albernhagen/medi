# Security: area elevations

Covers `PUT /areas/{id}/elevations`, `defaultElevationFeet` on `PATCH /areas/{id}` (MEDI-652, [ADR-0264](../architecture/adr/0264-default-elevation-per-area.md)), `GET /areas/{id}/elevations/suggested`, the `elevations` field on `POST /areas` and the area document, and the `elevationFeet` query on `GET /weather/forecast` and `GET /weather/probabilities` (MEDI-348, [ADR-0161](../architecture/adr/0161-derived-elevation-forecast.md), [feature](../features/area-elevations.md)).

## Entry points

| Entry point                                     | Who can reach it          | Authn/authz                                                                       | Note                                                                    |
| ----------------------------------------------- | ------------------------- | --------------------------------------------------------------------------------- | ----------------------------------------------------------------------- |
| `PUT /areas/{id}/elevations`                    | A signed-in, invited user | The sign-in middleware (ADR-0062); the user ID comes only from the verified token | Writes only under the caller's own `users/{uid}`; another user's is 404 |
| `PATCH /areas/{id}` with `defaultElevationFeet` | A signed-in, invited user | The same                                                                          | Writes one number under the caller's own `users/{uid}`; no outside call |
| `GET /areas/{id}/elevations/suggested`          | A signed-in, invited user | The same                                                                          | Reads the caller's own area only; no outside call                       |
| `elevationFeet` on the forecast and chances API | A signed-in, invited user | The same                                                                          | Works the answer out in memory; no Open-Meteo call for that elevation   |

## Mitigations in place

- **Bounded data.** At most 3 elevations an area; labels at most 60 characters with no control characters; feet must be finite, 0 to 20,500 and within 6,000 of the place's own. Bodies stay under the 4 KB cap of the other area routes. A refused body changes nothing.
- **No new spend.** A derived answer reads the forecast and ensembles at the place's own elevation, from the cache or the saved answers, so a user can't spend Open-Meteo calls by asking for many elevations. A bad `elevationFeet` is refused before any forecast call.
- **A default is one of the area's own elevations.** Any other is refused before a write, and every reader checks the stored one again. The email job works it out through a provider that can't call Open-Meteo, so a default never spends a call.
- **Labels are the user's own text**, kept on the user's area and never on the shared place, so no other user sees them.

## Open risks

None new. The per-user rate limit (ADR-0093) covers the new routes.
