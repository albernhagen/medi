# Security: web portal

Covers the web portal as a whole (`apps/web`). Each feature on it has its own file in this folder; a new one adds its entry points and risks there, not here.

## Entry points

- **Entry point:** Web portal (`apps/web`, ADR-0001)
- **Who can reach it:** Public at medi.andybernhagen.com on Cloud Run; live `/forecast` page, `/areas` (`/areas-table` without JavaScript)
- **Authn/authz:** `/sign-in`, `/forecast` and `/areas`: Firebase ID token in an HttpOnly cookie, checked by the API (ADR-0059, ADR-0062); all routes but sign-in, the public `/welcome` page, `/robots.txt`, the manifest, the icons, the service worker's script and the five addresses Claude calls (`mcp-sign-in.md`) need a session (ADR-0143, ADR-0212, ADR-0243, ADR-0303, ADR-0343), renewed with a refresh token in a second HttpOnly cookie (ADR-0223, R-MEDI-581 in `google-sign-in.md`)
- **Notes:**
  - Server calls the API; browser never does (ADR-0032, R-MEDI-17 in `location-lookup.md`, R-MEDI-88 in `live-forecast.md`)
  - Every page sends an enforced content security policy with a per-request script nonce, and the browser's two outside data hosts are the map tile host `tiles.openfreemap.org` and the terrain tile host `elevation-tiles-prod.s3.amazonaws.com`, which learn only the viewer's IP address and tile addresses (ADR-0169, ADR-0180, `content-security-policy.md`, R-MEDI-516 in `areas-map.md`)
  - Avalanche center HTML parsed into React elements, never set as HTML (`avalanche-forecast-page.md`)
  - Sign-in: `sign-in.md`
  - Every answer but the built files and those to Claude names its session's account in `x-medi-account`: a hash of the user ID, `none`, or `unknown` when the session couldn't be renewed just now (ADR-0334). `x-medi-renewed: 1` says the session was renewed for that answer. The same hash is already in the page and the navigation's cookie. The service worker reads it to delete another session's kept pages (`install-as-app.md`)
  - Signed-in forecast: `signed-in-api.md`
  - Areas dashboard and its add form: `areas-dashboard.md`
