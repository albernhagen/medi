# Area summary API

`GET /areas/{id}/summary` returns the AI summary and suggestions for one of the signed-in user's saved areas (MEDI-185). The forecast screen shows it for a saved area ([AI summary](ai-summary.md)).

It is its own call. `/areas/{id}/glance` stays cheap (ADR-0072), so a slow Claude call never holds up the rest of the screen.

## Response

- `status`: `ready`, `limit_reached`, `unavailable` or `not_configured`.
- `summary`, `suggestions` (`ride` and `avoid`: each item has `title`, `where`, `places` and `reason`), `watch`, `gaps`.
- `createdAt`: when the summary was made, in UTC.
- `forecastUrl`: the avalanche center's forecast page.

The text fields are left out when there is no summary to show.

## Statuses

- `ready`: a new or stored summary.
- `limit_reached`: the day's Claude calls (`MEDI_ANTHROPIC_DAILYCAP`, counted in Firestore for every API instance) are used up. The last stored summary comes back only when its avalanche forecast is still current.
- `unavailable`: the summary service failed (logged as an error), or the avalanche forecast has expired and no new summary can be made.
- `not_configured`: `MEDI_ANTHROPIC_APIKEY` is not set. The API still starts.

Another user's area, or a missing one, answers 404 with code `not_found`. A call without a valid sign-in answers 401.

## Timeouts

The API gives one request 75 seconds, and the web server gives up after 45. When the caller leaves first, the API still finishes the Claude call, which is already counted, and stores the summary, so the next request gets it at once.

## Wiring

`cmd/api/app.go` builds the Claude client with the shared Firestore call counter and the configured daily cap. The web client calls it with `getAreaSummary` in `apps/web/lib/medi-api-client.ts`.

## Limits

The daily cap of Claude calls is shared by every user, so one person opening many areas can use it up for the day (R-MEDI-185 in [ai-summary](../security/ai-summary.md)).
