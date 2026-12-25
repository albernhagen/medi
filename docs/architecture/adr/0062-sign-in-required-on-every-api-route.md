---
title: One sign-in middleware guards every API route but the health checks, and the forecast page sends a signed-out visitor to sign in
status: proposed
date: 2026-12-25
---

# ADR-0062: One sign-in middleware guards every API route but the health checks, and the forecast page sends a signed-out visitor to sign in

## Context

ADR-0059 added sign-in, but only `GET /me` checked the Firebase ID token. Every data route and the `/forecast` page were open, so anyone who could reach the API could spend its Open-Meteo budget. Medi is invite-only.

## Decision

- **One check in front of the API's routes.** `requireUser` in `apps/api/cmd/api/me.go` is a Gin middleware on a route group that holds every route but `GET /health` and `GET /ping`. It makes the check `GET /me` made (ADR-0059): 401 `unauthenticated`, 403 `not_invited`, 503 `keys_unavailable`, and `Cache-Control: no-store`. On success it puts the user (ID and email) in the request context (`auth.WithUser`, read with `auth.UserFrom`). `GET /me` now only reads that user.
- **Swagger only on a developer machine.** `/swagger/*` is registered only when `cfg.IsLocal()`, and then without a token.
- **A test guards the list.** `routes_test.go` walks every registered route and fails when one outside `openRoutes` (`/ping`, `/health`, local `/swagger/*any`) answers anything but 401 without a token.
- **The web server sends the token on every API call.** `app/forecast/load.ts` reads the `medi_session` cookie once per request (React `cache`) and passes it to the API client, which sends `Authorization: Bearer`. The browser still never calls the API (ADR-0032).
- **A signed-out visitor goes to sign in and back.** With no cookie, `/forecast` redirects to `/sign-in?next=/forecast?latitude=…&longitude=…` before any API call. After sign-in the action goes back to `next` only when it is a path on this site that starts with `/forecast?` (`returnPath`); anything else is dropped.
- **A 401 mid-visit asks to sign in again.** The API client throws `SignedOutError` on a 401. Each loader turns it into the same redirect. The forecast is awaited before the page streams, so that redirect is an HTTP redirect; a streamed part throws it from its own Suspense boundary, and Next.js sends the redirect in the stream, so no "didn't load" shows. The probabilities go to a browser component, so a small server part (`SignInOnExpiry`) awaits them and redirects, and the snow field stays on its loading line.
- **The web server's local rule matches the API's.** The web server uses the Auth emulator, and drops Secure from the session cookie, only when `MEDI_APP_ENVIRONMENT` is `local` and `K_SERVICE` is unset (`isLocalServer`), whatever `FIREBASE_AUTH_EMULATOR_HOST` says.

## Consequences

- No data route answers without a valid, invited token. A new route is guarded by default when added to the group, and the route test fails if one is added outside it.
- The home page and `/sign-in` stay open.
- The compose file sets `MEDI_APP_ENVIRONMENT: local` on `web` as well as `api`.
- There is still no token refresh: after an hour the visitor signs in again and comes back to the same point.
