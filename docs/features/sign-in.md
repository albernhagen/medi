# Sign-in

A friend signs in at `/sign-in` and is let in only if their email is invited (MEDI-93, [ADR-0059](../architecture/adr/0059-sign-in-session-and-get-me.md)). For now this works only against the local Firebase Auth emulator. The forecast page and every API route but the health checks need it ([signed-in-api.md](signed-in-api.md)).

## Product

- The home page links to **Sign in**. The page says Medi is invite-only and shows a "Test Google account" email field and a **Sign in with Google** button. On the emulator any email works and no Google account is used.
- **Invited email:** the browser goes back to the page it came from, or to the [areas dashboard](areas-dashboard.md) when there is none (MEDI-97). Opening `/sign-in` while signed in says "Signed in" and "You're signed in as friend@example.com", with a link to your areas and a **Sign out** button.
- **Not invited:** the page says "This email isn't invited to Medi yet, so you've been signed out. Ask the person who invited you to add it." No session is kept.
- **Sign out:** clears the session; the page says "You're signed out."
- **Not an email:** the field is marked and says "Enter an email address, such as friend@example.com."
- **Something failed** (emulator or API down): "Sign-in didn't work. Try again in a few minutes."
- **No emulator set up** (no `FIREBASE_AUTH_EMULATOR_HOST` on the web server, or the server isn't local: `MEDI_APP_ENVIRONMENT=local` and no `K_SERVICE`): "Sign-in isn't set up on this server yet."
- A session lasts as long as its token, at most an hour; then the page shows you signed out.
- The page fits a 360 px screen without scrolling sideways; a long email wraps.

To check it: `docker compose up --build`, open http://localhost:3000/sign-in, sign in as `friend@example.com` (signed in), sign out, then sign in as `other@example.com` (not invited). The invite list starts empty: first invite `friend@example.com` with the invite command ([invites.md](invites.md), [local-dev runbook](../runbooks/local-dev.md)). The emulator UI (http://localhost:4000, Authentication tab) lists each test account that signed in.

## Architecture

- **API, `GET /me`** (`apps/api/cmd/api/me.go`): behind the sign-in middleware (`middleware.go`, ADR-0062), which reads `Authorization: Bearer <token>` and calls `auth.Service.Me`; the handler writes the user from the request context. Answers 200 `{uid, email}`, 401 `unauthenticated` (no token, malformed, unsigned, expired, issued in the future, another project, unverified email), 403 `not_invited`, 503 `keys_unavailable`, or 503 `invites_unavailable` when the invite list can't be read. Always `Cache-Control: no-store`.
- **Rules** (`apps/api/internal/auth`): `Verifier` checks the token; the `InviteList` port is the Firestore invite list ([invites.md](invites.md)); `Service` joins them and remembers a yes for 60 seconds and a no for 5. Tokens over 4 KB are refused unread.
- **Keys** (`apps/api/internal/auth/googlekeys`): fetches Google's signing certificates with a 10-second timeout and a 64 KB cap, and caches them for their `max-age` (1 minute to 24 hours). An unknown key ID never triggers a new fetch while the cache is fresh.
- **Emulator mode** (`apps/api/internal/config`): with `FIREBASE_AUTH_EMULATOR_HOST` set the API accepts only the emulator's unsigned tokens, and refuses to start unless `MEDI_APP_ENVIRONMENT=local`, `K_SERVICE` is unset and the project starts with `demo-`.
- **Web** (`apps/web/app/sign-in/`): `page.tsx` reads the `medi_session` cookie and asks `GET /me`; `actions.ts` holds the sign-in and sign-out server actions; `flow.ts` and `session.ts` hold the rules; `sign-in-view.tsx` the markup. `apps/web/lib/auth-client.ts` calls the emulator's `accounts:signInWithIdp` with a fake Google credential, and `GET /me`. The cookie is HttpOnly, SameSite=Lax, path `/`, Secure unless the web server is local (`MEDI_APP_ENVIRONMENT=local` and no `K_SERVICE`). The browser never calls the API or sees the token in script.
- Tests: `apps/api/internal/auth/*_test.go`, `apps/api/internal/auth/googlekeys/googlekeys_test.go`, `apps/api/internal/config/config_test.go` (`TestLoadAuth`), `apps/api/cmd/api/me_test.go`, `apps/web/app/sign-in/sign-in.test.tsx`, `apps/web/lib/auth-client.test.ts`.
