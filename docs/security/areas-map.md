# Security: Areas map

Covers the Areas page map (MEDI-323), its base map style (MEDI-516), and its pin labels and `/areas-table`, the page without JavaScript (MEDI-322): `apps/web/app/areas/areas-map.ts`, `map-style.ts`, `zone-map.tsx`, `areas-map-view.tsx`, `areas-map-slot.tsx`, `lookupPlaceAction` in `actions.ts`, and `getAvalancheZones` and `lookupPlace` in `apps/web/lib/medi-api-client.ts`.

## Entry points

| Entry point                                    | Who can reach it                       | Authn/authz                                                               | Note                                                                                     |
| ---------------------------------------------- | -------------------------------------- | ------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- |
| `lookupPlaceAction` (Next.js server action)    | Anyone who can post to the web server  | Session cookie's token sent to the API; no token goes to sign-in          | Takes a latitude and longitude from the browser; Next.js checks the Origin header        |
| `GET /avalanche/zones` from the Areas page     | The Next.js server, once per page load | The session's token, then the API's sign-in check and per-user rate limit | No input from the browser                                                                |
| `GET /location/forecast-point` from the action | The Next.js server, once per click     | The session's token, then the API's sign-in check and per-user rate limit | The point is checked first; see [location lookup](location-lookup.md) for the API's side |
| `GET /areas-table` (web page, MEDI-322)        | Anyone who can reach the web server    | `proxy.ts` sends a visitor without a session to sign-in, as on `/areas`   | Reads the same list and glances as `/areas`; takes no input                              |

## Mitigations in place

- The browser never calls the API (ADR-0032). The action takes only two numbers; anything that isn't a finite number in range is refused before any request, so the browser can't choose another path or query.
- Each click makes at most one lookup, and panning and zooming make none. A user who clicks fast spends their own per-user rate limit (120 a minute), which the API enforces; the action passes a 429 back as a "too many requests" sentence.
- Both answers are untrusted and checked field by field: ratings must be 1 to 5 or `null`, points must be in range, names are capped at 200 characters, and more than 1,000 zones or 400,000 points is refused, which bounds the page's size and memory. Source links must be `https`, so the API can't put a script URL under the map.
- Names and places are rendered by React as text, never as HTML.
- Base map (MEDI-516): the browser may reach two tile hosts, `tiles.openfreemap.org` and `elevation-tiles-prod.s3.amazonaws.com`, in the content security policy's `img-src` and `connect-src` only (ADR-0169, ADR-0180). Zones and pins are GeoJSON drawn in the browser; the tile hosts get tile addresses, the style, sprites and font ranges, never area names, snow ranges or coordinates. A fetched base style is checked (`isMapStyle`) before use, and anything else falls back to the plain map. The map library writes source credits into the page as HTML, so `buildMapStyle` replaces every base source's credit with Medi's fixed one; the fetched style can't add markup. Pin labels are drawn by the map as text, never as HTML. Choosing a pin or row stays in the page: it makes no request and changes no address.

## Open risks

| ID         | Risk                                                                                                                                                                                                                                          | Severity | Status | Owner | Mitigation / next step                                                                            |
| ---------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------------------------------------------- |
| R-MEDI-516 | The two tile hosts see each viewer's IP address and the tile addresses in view, which can hint at where they ski. AWS hosts the terrain bucket; if its owner changed it, it could serve wrong elevation images, which only change the shading | low      | open   | Andy  | Same as R-MEDI-321-2; self-host tiles if that matters. Tiles are images, never script             |
| R-MEDI-323 | Each new point a signed-in user clicks can make one USGS and one OpenStreetMap call from the API. The per-user limit caps it at 120 lookups a minute per user                                                                                 | low      | open   | Andy  | The API's location cache keeps answers 30 days; lower the per-user limit for this route if abused |
