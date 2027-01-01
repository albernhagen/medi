# Security: Maps view

Covers the area page's Maps view (MEDI-811, ADR-0938): `maps*` in `apps/web/app/forecast`, `apps/web/lib/maps-client.ts`, and `getSnowTile`, `getSnowPoint` and `getMapStations` in `apps/web/lib/medi-api-client.ts`. What it does: [Maps view](../features/area-maps.md). The API's side: [snow map](snow-map.md) and [snow stations](snow-stations.md).

## Entry points

| Entry point                                    | Who can reach it                      | Authn/authz                                                                                                          | Note                                                   |
| ---------------------------------------------- | ------------------------------------- | -------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------ |
| `GET /forecast/maps/tiles/{layer}/{z}/{x}/{y}` | Anyone who can reach the web server   | `proxy.ts` sends a request without a session to sign-in; the session cookie's token goes to the API, which checks it | One of two words and three numbers in; a PNG out       |
| `GET /forecast/maps/point`                     | The same                              | The same                                                                                                             | Two numbers in; JSON out                               |
| `GET /forecast/maps/stations`                  | The same                              | The same                                                                                                             | Two numbers in; JSON out                               |
| `nearbyPlacesAction` (Next.js server action)   | Anyone who can post to the web server | The session cookie's token; no token goes to sign-in                                                                 | The page's own point; Next.js checks the Origin header |

## Mitigations in place

- Each route checks its input before any call: the layer against two words, the zoom and tile numbers against the API's range, the point as two numbers in range. Anything else answers 400. The API's address is built from the checked values, so the browser can't choose another path.
- The browser never sees the API's address or the token. A refused session answers 401, and the page goes to sign-in and back to a `/forecast` address built from the point.
- A tile is passed on only when its body starts as a PNG and is at most 4 MB, as `image/png` with `nosniff`. A page that isn't a picture becomes a 502.
- The other two answers are checked field by field. Station links must be `https` on the network's own site. One odd station makes the whole answer unreadable. Names show as text.
- Tiles are `private` and kept for an hour. They are the same for everyone and name no one. Every other answer is `no-store`.
- `map` and `show` in the address are compared with fixed lists, and never shown.
- The content security policy is unchanged: pictures and data come from Medi's own origin. The links to other maps are fixed `https` addresses, except the avalanche center's, which is checked to be a web address (some centers' pages are still `http`). They send no referrer.
- Each request counts toward the person's limit at the API ([rate limit](../features/rate-limit.md)).

## Open risks

None of its own. One person can use up the day's calls to NOAA ([R-MEDI-809](risks/R-MEDI-809.md)) or for map stations ([R-MEDI-810](risks/R-MEDI-810.md)).
