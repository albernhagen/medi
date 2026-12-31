---
title: Every API route but the health checks needs a valid Firebase sign-in, checked by one middleware
status: proposed; its return-path rule superseded by ADR-0070, its open home page by ADR-0143; its one-hour session replaced by ADR-0223
date: 2026-12-25
---

# ADR-0062: Every API route but the health checks needs a valid Firebase sign-in, checked by one middleware

## Context

Medi is invite-only (brief), but after MEDI-93 ([ADR-0059](0059-sign-in-session-and-get-me.md)) only `GET /me` checked who was asking. Every data route (forecast, probabilities, discussion, town forecast, avalanche, forecast point) answered anyone who could reach the API, and each one spends calls on a free or capped provider tier. The forecast page was open too. MEDI-95 closes both.

## Decision

- **One check, in front of the routes.** `apps/api/cmd/api/middleware.go` holds `requireSignIn`, a Gin middleware. It reads `Authorization: Bearer <ID token>` and calls the same `auth.Service.Me` that `GET /me` used: the token's signature, issuer, audience, expiry and verified email, then the invite list. It answers 401 `unauthenticated`, 403 `not_invited` or 503 `keys_unavailable`, the answers `GET /me` gave, and stops the request. On success it puts the `auth.User` (ID and email) in the request context (`auth.WithUser`, read with `auth.UserFrom`) for later handlers, such as MEDI-96's.
- **The routes it covers.** `registerRoutes` puts every route on one `signedIn` group behind the middleware. `GET /me` is on it and now only writes the user from the context, so there is one check and not two.
- **The open routes are a short, tested list.** `GET /health` and `GET /ping` stay open for Cloud Run and compose health checks. `/swagger/*` is registered only when `cfg.IsLocal()` (`MEDI_APP_ENVIRONMENT=local` and no `K_SERVICE`), with no token. A test (`TestRoutes_GivenNoToken_ThenEveryRouteButTheOpenOnesAnswers401`) walks the router's routes and fails when any route outside that list answers anything but 401 without a token.
- **The web server sends the session's token on every API call.** `app/forecast/load.ts` reads the `medi_session` cookie once per request (React `cache`) and passes it to the API client, which sends it as a bearer token. The browser still never calls the API (ADR-0032).
- **Signed out means sign in, not "couldn't load".** With no cookie, `/forecast` redirects to `/sign-in?next=/forecast?latitude=…&longitude=…`. When the API answers 401 during a visit, the client throws `SignedOutError` and the loader turns it into the same redirect. A 403 `not_invited`, for an email that has left the invite list, goes to `/sign-in` too, with the "not invited" message; for a part that streams in later, Next.js sends that redirect inside the stream. After sign-in the action goes back to `next` only when it starts with `/forecast?` and has no backslash, space or control character; anything else is ignored.
- **The web server's local rule is the API's.** It uses the Auth emulator, and sets the cookie without Secure, only when `MEDI_APP_ENVIRONMENT` is `local` and `K_SERVICE` is unset. `FIREBASE_AUTH_EMULATOR_HOST` alone no longer turns either on.

## Consequences

- No data route answers without a valid, invited sign-in, so a stranger can't spend the Open-Meteo daily cap or the other providers' calls.
- A new route is signed-in by default when added to the group; adding one outside it fails the route test unless the open list changes too, which a reviewer sees.
- The home page and `/sign-in` stay open. `/forecast` always needs a session, even with no point in the address.
- The probability panel is passed to the browser as a promise that never rejects, and a redirect can't work there, so a 401 on that call alone says that the sign-in ended and to reload the page, which goes to sign-in. The forecast call, which the page waits for first, redirects, so this only happens when the token expires in the seconds between the two calls.
- There is still no token refresh (out of scope): after an hour the visitor signs in again and comes back to the same point.
- Compose sets `MEDI_APP_ENVIRONMENT=local` on the web container so local sign-in keeps working.
