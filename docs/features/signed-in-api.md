# Signed-in API and forecast page

Every API route but `GET /health`, `GET /ping` and the open half of [Claude's sign-in](mcp-connection.md) needs a valid sign-in, and the forecast page asks a signed-out visitor to sign in first (MEDI-95, [ADR-0062](../architecture/adr/0062-every-api-route-needs-sign-in.md)). Sign-in itself is in [sign-in.md](sign-in.md).

## Product

- **Signed out, opening a forecast:** `/forecast?latitude=39.1&longitude=-107.6` goes to `/sign-in`, which says "Sign in to see this forecast." After sign-in the visitor is back on the same forecast, at its `#avalanche` or `#discussion` section if the link named one ([sign-in.md](sign-in.md)).
- **Session ends during a visit** (signed out in another tab, or renewal was refused; see [sign-in.md](sign-in.md)): the next forecast page load goes to sign-in the same way, never to a "couldn't load" message.
- **Signed in:** the forecast page shows every section it showed before: summary, charts, snow field and probabilities, discussion or town forecast and alerts, and avalanche forecast.
- **Already signed in on `/sign-in` with a forecast to go back to:** the page shows a **Back to the forecast** link.
- **Everything else signed out:** `/` goes to the public [marketing page](welcome-page.md), `/welcome` (MEDI-592, [ADR-0243](../architecture/adr/0243-public-marketing-page.md)). Any other address, unknown ones included, goes to `/sign-in`, which shows without the page links (MEDI-413, [ADR-0143](../architecture/adr/0143-the-whole-web-portal-needs-sign-in.md)). The app manifest, icons and `/robots.txt`, which are not pages, answer too ([install-as-app.md](install-as-app.md)), and so do the addresses [Claude calls](mcp-connection.md).
- **Signed in, opening `/`:** goes to `/areas`.
- A return address that isn't a forecast, the areas dashboard, the Alerts page or a [request to connect Claude](mcp-connection.md) on this site is ignored: after sign-in the visitor goes to `/areas` ([areas-dashboard.md](areas-dashboard.md)).

To check it: `docker compose up --build`, open http://localhost:3000/forecast?latitude=39.1&longitude=-107.6 signed out (goes to sign-in), sign in as `friend@example.com` (back on the forecast). `curl -i localhost:8080/weather/forecast?latitude=39.1&longitude=-107.6` answers 401; `curl -i localhost:8080/health` answers 200.

## Architecture

- **API middleware** (`apps/api/cmd/api/middleware.go`, `requireSignIn`): reads `Authorization: Bearer <token>`, calls `auth.Service.Me`, and answers 401 `unauthenticated`, 403 `not_invited`, 503 `keys_unavailable` or 503 `invites_unavailable` (the invite list can't be read, [invites.md](invites.md)) with `Cache-Control: no-store`. On success it puts the user in the request context: `auth.UserFrom(c.Request.Context())` returns the ID and email.
- **Routes** (`apps/api/cmd/api/routes.go`): every route goes on the `signedIn` group. Open: `GET /ping`, `GET /health`, `/swagger/*` only when `cfg.IsLocal()`, and four routes Claude signs in through ([mcp-connection.md](mcp-connection.md)), which also has `/mcp` with its own tokens. `GET /me` reads the user from the context.
- **Web check** (`apps/web/proxy.ts`): runs before every route and renews a session that has ended or is about to ([ADR-0223](../architecture/adr/0223-session-renewal-with-a-refresh-cookie.md)), then redirects a request still without the `medi_session` cookie to `/sign-in` (from `/`, to `/welcome`). The open list is `OPEN_PATHS` in `apps/web/app/sign-in/session.ts`. It only looks for the cookie; the API checks the token.
- **Web loader** (`apps/web/app/forecast/load.ts`): reads the `medi_session` cookie once per request and passes the token to `createMediApiClient` (`apps/web/lib/medi-api-client.ts`), which sends it on every call and throws `SignedOutError` on 401. The loader turns a missing cookie or that error into a redirect to `/sign-in?next=…`.
- **Return path** (`apps/web/app/sign-in/session.ts`, `returnPath`): kept only when it starts with `/forecast?`, or is `/areas` or starts with `/areas?` (ADR-0070), the same for `/notifications`, or starts with `/connect?` (ADR-0343); is at most 512 characters, or 4,000 once encoded for `/connect?`; and has no backslash, space or control character. The sign-in form carries it as a hidden `next` field; a failed try keeps it. In the browser, `withSection` adds `#avalanche` or `#discussion` from the sign-in page's address to a forecast path, unless that would pass 512 characters (MEDI-547).
- **Local rule** (`isLocalServer`, `emulatorHost`): the web server uses the Auth emulator and a non-Secure cookie only when `MEDI_APP_ENVIRONMENT=local` and `K_SERVICE` is unset.
- Tests: `apps/api/cmd/api/middleware_test.go` (the route walk, the context, 401/403/503), `apps/web/proxy.test.ts` (the web route walk), `apps/web/app/forecast/page.test.tsx` ("ForecastPage and sign-in"), `apps/web/lib/medi-api-client-auth.test.ts`, `apps/web/app/sign-in/return-path.test.tsx`.
