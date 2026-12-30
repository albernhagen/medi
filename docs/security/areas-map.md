# Security: Areas map

Covers the Areas page map (MEDI-323): `apps/web/app/areas/areas-map.ts`, `areas-map-view.tsx`, `areas-map-slot.tsx`, `lookupPlaceAction` in `actions.ts`, and `getAvalancheZones` and `lookupPlace` in `apps/web/lib/medi-api-client.ts`.

## Entry points

| Entry point                                    | Who can reach it                       | Authn/authz                                                               | Note                                                                                     |
| ---------------------------------------------- | -------------------------------------- | ------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- |
| `lookupPlaceAction` (Next.js server action)    | Anyone who can post to the web server  | Session cookie's token sent to the API; no token goes to sign-in          | Takes a latitude and longitude from the browser; Next.js checks the Origin header        |
| `GET /avalanche/zones` from the Areas page     | The Next.js server, once per page load | The session's token, then the API's sign-in check and per-user rate limit | No input from the browser                                                                |
| `GET /location/forecast-point` from the action | The Next.js server, once per click     | The session's token, then the API's sign-in check and per-user rate limit | The point is checked first; see [location lookup](location-lookup.md) for the API's side |

## Mitigations in place

- The browser never calls the API (ADR-0032). The action takes only two numbers; anything that isn't a finite number in range is refused before any request, so the browser can't choose another path or query.
- Each click makes at most one lookup, and panning and zooming make none. A user who clicks fast spends their own per-user rate limit (120 a minute), which the API enforces; the action passes a 429 back as a "too many requests" sentence.
- Both answers are untrusted and checked field by field: ratings must be 1 to 5 or `null`, points must be in range, names are capped at 200 characters, and more than 1,000 zones or 400,000 points is refused, which bounds the page's size and memory. Source links must be `https`, so the API can't put a script URL under the map.
- Names and places are rendered by React as text, never as HTML.

## Open risks

| ID         | Risk                                                                                                                                                          | Severity | Status | Owner | Mitigation / next step                                                                            |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------------------------------------------- |
| R-MEDI-323 | Each new point a signed-in user clicks can make one USGS and one OpenStreetMap call from the API. The per-user limit caps it at 120 lookups a minute per user | low      | open   | Andy  | The API's location cache keeps answers 30 days; lower the per-user limit for this route if abused |
