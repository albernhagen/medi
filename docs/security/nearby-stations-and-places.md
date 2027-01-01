# Security: nearby stations and places

Covers the forecast page's "Nearby stations and places" section and `GET /places/around` (MEDI-306, ADR-0206): `apps/api/cmd/api/placesaround.go`, `apps/api/internal/places/nearby.go`, `Near` in `apps/api/internal/providers/photon`, and `actions.ts`, `nearby-section.tsx` and `nearby-view.tsx` in `apps/web/app/forecast`.

## Entry points

In short:

- **Entry point:** Nearby stations and places (`GET /places/around`, the forecast page's section and its two server actions, ADR-0206)
- **Who can reach it:** Same as the Go API ([go-api.md](go-api.md)); the actions, anyone who can post to the web server
- **Authn/authz:** Same as the Go API ([go-api.md](go-api.md)); the actions send the session cookie's token
- **Note:** Calls Photon and USGS over HTTPS without a key with the opened point; 24-hour cache per point, its own daily caps (1,000 Photon and 2,500 USGS calls per API process), at most 5 USGS calls a point (R-MEDI-306, R-MEDI-306-2)

In detail:

| Entry point                                                         | Who can reach it                      | Authn/authz                                                           | Note                                                                             |
| ------------------------------------------------------------------- | ------------------------------------- | --------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| `GET /places/around`                                                | Signed-in, invited users              | Firebase ID token, the one middleware (ADR-0062), per-user rate limit | Two numbers in; at most 1 Photon and 5 USGS calls for a new point                |
| `stationDepthAction`, `lookUpNearbyAction` (Next.js server actions) | Anyone who can post to the web server | Session cookie's token sent to the API; no token goes to sign-in      | Take a point from the browser; Next.js checks the Origin header against the host |

## Mitigations in place

- The route checks the point before any outside call. The point reaches Photon and USGS only as query parameters; the host, radius, tags and limit are fixed.
- Outside calls are bounded: 24-hour cache per point, 1,000 points, at most 1,000 Photon and 2,500 USGS calls a UTC day from one API process, counted apart from place search, 3-second (Photon) and 8-second (USGS) timeouts, and at most 5 USGS calls for each Photon call.
- Photon's answer is untrusted: 1 MB cap, coordinates in range, US and Canada only, three kinds only. The web checks every field again: links must be `https` on the station network's own site, and one odd item makes the whole answer unreadable. Names show as text.
- The server actions check that the point is two finite numbers in range before calling the API. The page to return to after sign-in is rebuilt as a `/forecast` address from the bound point, so a changed value can't send a visitor to another site.
- Errors and logs from Photon never hold the point: the 503 is a fixed message.
- The browser still never calls the API (ADR-0032), and the section has no map: that is the [Maps view](area-maps.md)'s (MEDI-811), which uses `lookUpNearbyAction`.

## Open risks

| ID           | Risk                                                                                                                                                                                                                                                          | Severity | Status | Owner | Mitigation / next step                                              |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------------- |
| R-MEDI-306   | Opening many new points spends the day's nearby calls: past 1,000 on one API process, new points show no nearby places until midnight UTC. One user at 140 requests a minute could do it in about 8 minutes. Place search has its own calls and keeps working | low      | open   | Andy  | Invited users only; add a per-user cap if logs show it              |
| R-MEDI-306-2 | Photon and USGS see the coordinates of points people open (Photon's rounded to about 11 m), from Medi's servers, with nothing about who                                                                                                                       | low      | open   | Andy  | Same as the location lookup's calls to OpenStreetMap and USGS today |
