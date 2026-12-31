# Security: forecast elevations

Covers the forecast page's `elevation` address parameter, the "Edit elevations" server action and the glance's `elevations` field (MEDI-350, [feature](../features/forecast-elevations.md)). The API routes it calls are in [area-elevations.md](area-elevations.md).

## Entry points

| Entry point                              | Who can reach it          | Authn/authz                                                        | Note                                                              |
| ---------------------------------------- | ------------------------- | ------------------------------------------------------------------ | ----------------------------------------------------------------- |
| `elevation` on `/forecast`               | A signed-in, invited user | The web's session check and the API's sign-in (ADR-0062, ADR-0143) | Used only when the user's own shown area follows it; else ignored |
| `setElevationsAction` (server action)    | A signed-in, invited user | The session cookie's token; Next.js checks the action's Origin     | Calls `PUT /areas/{id}/elevations` for the caller's own area only |
| `elevations` on `GET /areas/{id}/glance` | A signed-in, invited user | The same as the glance                                             | Worked out in memory from the stored forecast; no Open-Meteo call |

## Mitigations in place

- **The address can't choose what the API is asked.** The `elevation` value must be a whole number of feet from 0 to 20,500 and one of the user's own area's elevations; anything else shows the place's own and sends no `elevationFeet`.
- **Untrusted rows.** The server action reads at most 3 rows of short text, checks the area ID against the plain ID pattern before it reaches a URL, and checks labels and feet as the API does. The API checks again and writes only under the caller's `users/{uid}`.
- **Untrusted answers.** The client reads the API's elevations (at most 3, labels at most 200 characters, feet 0 to 20,500) and the forecast's notes (at most 5, each at most 400 characters). An odd label or height makes the whole answer unreadable; an odd snow window on the glance is a dash, and an odd note is dropped. Labels and notes render as React text, never HTML.
- **No new spend.** The glance's other elevations and the forecast at another elevation reuse the forecast already read for the place's own, so no number of elevations or switches costs an Open-Meteo call.
- **Open rows** (MEDI-637). The tab's session storage holds only the ids of the areas whose elevation rows are open. It is read as untrusted: anything but a list of text means none are open, and an id is only compared with the user's own areas.

## Open risks

None new. The per-user rate limit (ADR-0093) covers the action and the routes.
