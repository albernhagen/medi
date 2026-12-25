# Sign-in required on the API and the forecast page

## Product

Medi is invite-only, and now every data request checks it. Without a valid sign-in the API answers 401, and `/forecast` sends the visitor to `/sign-in`. After signing in they come back to the same point. When the session ends during a visit (it lasts an hour), the page asks them to sign in again instead of showing "didn't load". The home page stays open.

## How to use it

- Locally, `docker compose up`, open `/forecast?latitude=39.11539&longitude=-107.6584`, sign in with the invited email (`friend@example.com` by default), and the page opens at that point.
- To call the API by hand, sign in on the emulator first, then send `Authorization: Bearer <ID token>`. `GET /health` and `GET /ping` need no token. `/swagger/index.html` is served only when the API runs locally.

## Architecture

- API: `requireUser` (`apps/api/cmd/api/me.go`) wraps every route but `/health` and `/ping`; it puts the user in the request context (`auth.UserFrom`). `apps/api/cmd/api/routes_test.go` fails when a route outside `openRoutes` answers without a token.
- Web: `app/forecast/load.ts` reads the `medi_session` cookie once per request and sends it on every call; a 401 (`SignedOutError` from `lib/medi-api-client.ts`) becomes a redirect to `/sign-in?next=…`. `returnPath` in `app/sign-in/session.ts` keeps only `/forecast?…` paths on this site.
- Decision: [ADR-0062](../architecture/adr/0062-sign-in-required-on-every-api-route.md).
