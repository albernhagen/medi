# Per-user rate limit

The API answers at most 120 requests a minute per signed-in user, however many API instances run, up to `MEDI_RATELIMIT_MAXINSTANCES` (1 by default, as prod runs one). This stops one account from running up Claude or Open-Meteo use before more people are invited (R3 in [go-api.md](../security/go-api.md), R-MEDI-95 in [signed-in-api.md](../security/signed-in-api.md)).

## Product

- Each signed-in user has a count of requests in a one-minute window on each API instance. The window starts at that user's first request to that instance.
- Each instance allows its share: the limit divided by the most instances that may run, rounded down. With the default of 1 instance that is the whole 120. Set to 3, each instance allows 40 a minute, so 3 together allow 120 ([ADR-0140](../architecture/adr/0140-per-user-rate-limit-across-instances.md)), and with only one of them running a user gets 40, three forecast pages: raise the setting only together with Cloud Run's maximum instances.
- Past the limit the API answers HTTP 429 with `{"error": "...", "code": "rate_limited"}` and a `Retry-After` header in whole seconds until the window ends. The handler does not run.
- Around a window's end a user can send up to twice the limit within a few seconds, never more in any minute; the daily caps bound the cost ([ADR-0093](../architecture/adr/0093-per-user-rate-limit-in-memory.md)).
- Other users are not affected. When the window ends, the user is served again.
- `GET /health`, `GET /ping` and, on a developer machine, `/swagger` have no limit. Requests that fail sign-in are not counted: the limit sits after the sign-in check and keys on the Firebase user ID.
- Every signed-in route shares one limit. Routes that call Claude have no lower limit yet.
- The limit is sized from what the web app sends ([ADR-0172](../architecture/adr/0172-per-user-rate-limit-sized-from-page-requests.md), MEDI-487). Opening, saving and renaming five areas within three minutes, then opening Areas, stays under it, also if five nearby places were added after each save, and so does Areas with 25 areas followed by three forecast pages in a minute.
- When the limit is reached, each part of the forecast page and the Areas page says there were too many requests and when to try again, from `Retry-After` ("Try again in 40 seconds"; "in a minute" without it). That covers the forecast, the avalanche forecast, both discussions, the chance bands, the nearby stations and places, a station's 30-day depth, the season snowpack, the accuracy table, the AI summary, the Canadian town forecast, the public reports, the Areas list and each Areas row. None of them says the data didn't load. Place search says so in its own words. The "Right now" line leaves its station sentence out, as it does on any failure.

## Requests per page

Counted by `apps/web/app/areas/request-count.test.tsx` against a fake API. Change these numbers, the test and the scenario tests in `apps/api/cmd/api/ratelimit_test.go` together.

| What the user does                                                     | API requests   | Which                                                                                                                                                                                                                                                                              |
| ---------------------------------------------------------------------- | -------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Opens a forecast page                                                  | up to 13       | Saved areas, forecast, NWS discussion, avalanche forecast, CAIC discussion, nearby stations, nearby places, avalanche zones, season snowpack, accuracy, probabilities, a saved area's AI summary and video summary                                                                 |
| Saves an area through the add-place sheet                              | 17 to 19       | Up to 2 look-ups (shared places, the elevation), the saved areas and `POST /areas`, a `PATCH /areas/{id}` when the user's name for a shared place isn't that place's own, and the nearby places offered once it is saved; then the new area's forecast page (13), which Done opens |
| Adds a nearby place on the saved screen                                | 3              | The saved areas, the shared places near it and `POST /areas`. Five of them after a save make 20 with the save, before the forecast page                                                                                                                                            |
| Saves an area without JavaScript                                       | 14             | `POST /areas`, then the forecast page once more: Next.js renders the current page again when the action revalidates a path                                                                                                                                                         |
| Renames an area on its forecast page                                   | 14             | `PATCH /areas/{id}`, then the forecast page once more. The page no longer refreshes itself after a rename, which loaded it a second time (27)                                                                                                                                      |
| Opens Areas with 25 saved areas                                        | 28             | The list, one glance per area, `GET /me` for the owner's invites link, and `GET /avalanche/zones` for the map                                                                                                                                                                      |
| Opens Areas without JavaScript                                         | up to 54       | The 28 above, then `/areas-table`, where the browser is sent: the list and one glance per area                                                                                                                                                                                     |
| Presses Refresh, or comes back to a page with data over 15 minutes old | up to 14 or 28 | The same as opening the forecast page or Areas, once for each press or return ([refresh-page-data.md](refresh-page-data.md)). One more, `GET /snow/depth`, when a station's row is open                                                                                            |
| Opens a station's row on a forecast page                               | 1              | `GET /snow/depth`, the first time after the page's data loads                                                                                                                                                                                                                      |
| Presses an unnamed point on a forecast's map                           | 1              | `GET /location/forecast-point`. Pressing a pin makes none                                                                                                                                                                                                                          |
| Clicks a place on the Areas map                                        | 1              | `GET /location/forecast-point`. Panning, zooming and choosing a pin make none                                                                                                                                                                                                      |

A Canadian point makes fewer: no NWS discussion or accuracy, but the season snowpack, the town forecast and public reports. The page title, the area header and the page share one answer per call within a request.

## Settings

| Variable                      | Default | Meaning                                                                                                                          |
| ----------------------------- | ------- | -------------------------------------------------------------------------------------------------------------------------------- |
| `MEDI_RATELIMIT_PERMINUTE`    | `120`   | Requests per user per minute across every instance; at least `MEDI_RATELIMIT_MAXINSTANCES` (startup refuses less)                |
| `MEDI_RATELIMIT_MAXINSTANCES` | `1`     | The most API instances that may run at once, 1 to 100. Keep it at or above Cloud Run's maximum instances, or the limit is passed |

## How it works

`internal/ratelimit` keeps a count and a reset time per user ID in memory. `ratelimit.PerInstance` works out each instance's share, and `cmd/api` builds the limiter with it. Nothing is read or written in shared storage, so each instance limits its users even when Firestore is down; a restart clears that instance's counts. An entry is dropped once its window has ended, swept at most once a minute, so memory holds only users seen in the last two minutes. `cmd/api` adds the `rateLimit` middleware to the `signedIn` group after `requireSignIn`.

The web app's API client (`apps/web/lib/medi-api-client.ts`) turns 429 `rate_limited` into a `rate_limited` result with the seconds from `Retry-After` for every read the forecast and Areas pages make; `apps/web/lib/rate-limit.ts` reads the header and words the wait.

Tests use an injected clock: `internal/ratelimit/ratelimit_test.go` (including 3 instances: a steady stream and the worst burst stay within twice the limit in any minute), `cmd/api/ratelimit_test.go` (the scenarios above at the default settings, and a 429 past 120). The web side: `apps/web/app/areas/request-count.test.tsx` and `apps/web/lib/rate-limit.test.ts`.
