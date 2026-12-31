# Sign-in

A friend signs in at `/sign-in` and is let in only if their email is invited (MEDI-93, [ADR-0059](../architecture/adr/0059-sign-in-session-and-get-me.md)). Locally this runs against the Firebase Auth emulator; on the deployed site it uses the friend's real Google account (MEDI-202, [ADR-0095](../architecture/adr/0095-google-sign-in-by-server-side-code-flow.md)). The forecast page and every API route but the health checks need it ([signed-in-api.md](signed-in-api.md)).

## Product

- Signed out, every address goes to the sign-in page (MEDI-413). It says Medi is invite-only and shows a **Sign in with Google** button.
- **Deployed site (Google):** the button goes to Google's account chooser. After the friend picks an account, Google sends them back and the server signs them in. There is no email field.
- **Local (emulator):** above the button is a "Test Google account" email field. Any email works and no Google account is used.
- **Invited email:** the browser goes back to the page it came from, or to the [areas dashboard](areas-dashboard.md) when there is none (MEDI-97). Opening `/sign-in` while signed in says "Signed in" and "You're signed in as friend@example.com", with a link to your areas and a **Sign out** button.
- **Not invited:** the page says "This email isn't invited to Medi yet, so you've been signed out. Ask the person who invited you to add it." No session is kept.
- **Google sign-in didn't finish** (the friend cancelled at Google, the 10 minutes ran out, or a check failed): "Sign-in with Google didn't finish. Press Sign in with Google to try again." No session is kept, and the page to go back to is kept for the next try.
- **Sign out:** clears the session on this device; the page says "You're signed out."
- **Not an email** (emulator only): the field is marked and says "Enter an email address, such as friend@example.com."
- **Something failed** (emulator, Firebase or API down): "Sign-in didn't work. Try again in a few minutes."
- **Not set up** (no emulator on a local server, and not all four Google settings): "Sign-in isn't set up on this server yet."
- **You stay signed in** on a device until 30 days pass without opening Medi, or you sign out there. Medi renews the session on its own while you use it (MEDI-581). Taking an email off the invite list still ends access within a minute.
- **Google can't be reached** when the session needs renewing (about once an hour): Medi shows the sign-in page after a few seconds. Opening it again once Google answers signs you back in with no click.
- The page fits a 360 px screen without scrolling sideways; a long email wraps.

To check it locally: `docker compose up --build`, open http://localhost:3000/sign-in, sign in as `friend@example.com` (signed in), sign out, then sign in as `other@example.com` (not invited). The invite list starts empty: first invite `friend@example.com` with the invite command ([invites.md](invites.md), [local-dev runbook](../runbooks/local-dev.md)). The emulator UI (http://localhost:4000, Authentication tab) lists each test account that signed in. Real Google sign-in is checked live by Andy with an invited and an uninvited account, after the Google provider and OAuth client are set up by hand.

## Settings

The web server picks how to sign in from its environment:

1. **Emulator**, on a local server (`MEDI_APP_ENVIRONMENT=local`, no `K_SERVICE`) with `FIREBASE_AUTH_EMULATOR_HOST`. The Google routes then answer 404.
2. **Google**, when all four are set: `MEDI_PUBLIC_URL` (the site's https address; the redirect URI is `<MEDI_PUBLIC_URL origin>/sign-in/callback`), `MEDI_GOOGLE_CLIENTID`, `MEDI_GOOGLE_CLIENTSECRET` (a secret) and `MEDI_FIREBASE_APIKEY` (Firebase's web API key, not a secret).
3. **Not set up**, otherwise.

## Architecture

- **API, `GET /me`** (`apps/api/cmd/api/me.go`): behind the sign-in middleware (`middleware.go`, ADR-0062), which reads `Authorization: Bearer <token>` and calls `auth.Service.Me`; the handler writes the user from the request context. Answers 200 `{uid, email}`, 401 `unauthenticated` (no token, malformed, unsigned, expired, issued in the future, another project, unverified email), 403 `not_invited`, 503 `keys_unavailable`, or 503 `invites_unavailable` when the invite list can't be read. Always `Cache-Control: no-store`.
- **Rules** (`apps/api/internal/auth`): `Verifier` checks the token; the `InviteList` port is the Firestore invite list ([invites.md](invites.md)); `Service` joins them and remembers a yes for 60 seconds and a no for 5. Tokens over 4 KB are refused unread.
- **Keys** (`apps/api/internal/auth/googlekeys`): fetches Google's signing certificates with a 10-second timeout and a 64 KB cap, and caches them for their `max-age` (1 minute to 24 hours). An unknown key ID never triggers a new fetch while the cache is fresh.
- **Emulator mode** (`apps/api/internal/config`): with `FIREBASE_AUTH_EMULATOR_HOST` set the API accepts only the emulator's unsigned tokens, and refuses to start unless `MEDI_APP_ENVIRONMENT=local`, `K_SERVICE` is unset and the project starts with `demo-`.
- **Web** (`apps/web/app/sign-in/`): `page.tsx` reads the `medi_session` cookie and asks `GET /me`; `actions.ts` holds the emulator sign-in and the sign-out server actions; `flow.ts` and `session.ts` hold the rules, including `signInMode`, which picks emulator, Google or not set up; `sign-in-view.tsx` the markup. `apps/web/lib/auth-client.ts` calls the emulator's `accounts:signInWithIdp` with a fake Google credential, and `GET /me`. The session cookies are HttpOnly, SameSite=Lax, path `/`, Secure unless the web server is local (`MEDI_APP_ENVIRONMENT=local` and no `K_SERVICE`). `sessionCookies` in `apps/web/lib/session-renewal.ts` builds both, so they are always set or cleared together. The browser never calls the API or sees a token in script.
- **Google code flow** (`google/route.ts`, `callback/route.ts`, rules in `google-flow.ts`): the start route sets state, nonce, PKCE verifier and return path cookies (HttpOnly, Secure, SameSite=Lax, path `/sign-in`, 10 minutes) and redirects to Google with scope `openid email`. The callback checks state, trades the code at Google's token endpoint (`exchangeGoogleCode`), checks the ID token's issuer, audience, expiry and nonce, trades it at Firebase's `accounts:signInWithIdp` (`signInWithGoogleIdToken`), and then asks `GET /me` like the emulator path (`flow.ts keepIfInvited`). It always clears the flow cookies. No Firebase code runs in the browser. Security: [google-sign-in.md](../security/google-sign-in.md).
- **Session renewal** (`apps/web/proxy.ts`, rule in `apps/web/lib/session-renewal.ts`, [ADR-0223](../architecture/adr/0223-session-renewal-with-a-refresh-cookie.md)): sign-in also keeps Firebase's refresh token, in the `medi_refresh` cookie. Before a page, a server action or `/search/places` runs, and `medi_session` is missing or has 5 minutes or less left, the proxy trades the refresh token for a new ID token (`renewFirebaseTokens`, 3-second timeout, one try, at most 300 calls a minute for the whole web server). It sets both cookies and passes the new ID token on in the same request. When Firebase refuses the token, it clears both. Any other failure leaves them as they are. The Google routes and forms sent to `/sign-in` set the session themselves and are skipped.
- Tests: `apps/api/internal/auth/*_test.go`, `apps/api/internal/auth/googlekeys/googlekeys_test.go`, `apps/api/internal/config/config_test.go` (`TestLoadAuth`), `apps/api/cmd/api/me_test.go`, `apps/web/app/sign-in/sign-in.test.tsx`, `apps/web/app/sign-in/google-sign-in.test.ts` (the Google flow and both routes, with a fake fetch), `apps/web/lib/auth-client.test.ts`, `apps/web/lib/session-renewal.test.ts` (the rule, and the proxy with a fake token endpoint).
