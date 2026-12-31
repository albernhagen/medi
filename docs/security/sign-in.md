# Security: sign-in and GET /me

Covers the sign-in page (`apps/web/app/sign-in/`, `apps/web/lib/auth-client.ts`), the API's `GET /me` (`apps/api/cmd/api/me.go`) and the token checks in `apps/api/internal/auth` (MEDI-93, [ADR-0059](../architecture/adr/0059-sign-in-session-and-get-me.md)). Real Google sign-in on the deployed site has its own file: [google-sign-in.md](google-sign-in.md).

## Entry points

| Entry point                                                        | Who can reach it                   | Authn/authz                                                                    | Note                                                                                                                                                            |
| ------------------------------------------------------------------ | ---------------------------------- | ------------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /sign-in`                                                     | Anyone who can load the web portal | Reads the `medi_session` cookie, checked by the API; the proxy renews it first | Only a fixed list of `?status=` values is shown; anything else is ignored                                                                                       |
| Sign-in and sign-out server actions                                | Anyone who can load the web portal | Next.js checks the Origin header                                               | Email: trimmed, at most 254 characters, a simple address shape                                                                                                  |
| `GET /me` on the API                                               | Whoever can reach the API          | Firebase ID token in `Authorization: Bearer`                                   | 401 bad token, 403 not invited, 503 keys unavailable                                                                                                            |
| Outbound: Google's certificate URL                                 | The API, not in emulator mode      | HTTPS, no credentials                                                          | 10-second timeout, 64 KB cap, at most 10 keys, cached for `max-age`                                                                                             |
| Outbound: Auth emulator `accounts:signInWithIdp` and `securetoken` | The web server, emulator mode only | None (local emulator)                                                          | 10-second timeout for sign-in, 3 for a renewal; at most 300 renewals a minute; the ID token is at most 4 KB, and sign-in keeps it only after `GET /me` says 200 |

## Mitigations in place

- The API checks every token: RS256 signature against Google's keys, issuer and audience for `MEDI_AUTH_PROJECTID`, expiry, issue time (5 minutes of clock skew), a subject and a verified email. Only `RS256` is accepted outside emulator mode, so `alg: none` and other algorithms get 401.
- Emulator tokens are unsigned. The API accepts them only when `FIREBASE_AUTH_EMULATOR_HOST` is set, and then refuses to start unless `MEDI_APP_ENVIRONMENT=local`, Cloud Run's `K_SERVICE` is unset and the project starts with `demo-`. In that mode it refuses signed tokens, so the two kinds never mix.
- An unknown key ID never makes the API fetch Google's certificates again while its cache is fresh, so bad tokens can't drive outbound calls. A failed fetch is remembered for 10 seconds, so an outage costs one call per 10 seconds, not one per sign-in. Callers share one fetch and stop waiting when their own request ends.
- The invite list is compared without case after trimming; an empty setting lets nobody in.
- The ID token and the refresh token live only in HttpOnly, SameSite=Lax cookies on the web server's origin, Secure unless the web server is local by the API's rule (`MEDI_APP_ENVIRONMENT=local`, no `K_SERVICE`). Scripts in the page can't read them, and the browser never calls the API: the Next.js server does, with the ID token only (ADR-0032).
- A 403 or any failure at sign-in clears both cookies, and so does signing out. The ID token's cookie expires with it, at most an hour; the refresh cookie 30 days after last use ([google-sign-in.md](google-sign-in.md)).
- Errors show fixed sentences. Logs get the HTTP status or error name, never the token or a response body.

## Open risks

| ID          | Risk                                                                                                                                                                       | Severity | Status | Owner | Mitigation / next step                                                                                        |
| ----------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------------------------------------------------------- |
| R-MEDI-93   | A deploy that sets `FIREBASE_AUTH_EMULATOR_HOST` and `MEDI_APP_ENVIRONMENT=local` on a host other than Cloud Run would accept forged unsigned tokens for the demo- project | medium   | open   | Andy  | Never set either in deployed config; the start check catches Cloud Run (`K_SERVICE`) and any non-demo project |
| R-MEDI-93-2 | The API has no rate limit on its sign-in check. MEDI-95 put every other route and the forecast page behind it (`signed-in-api.md`)                                         | medium   | open   | Andy  | Add a per-client rate limit before deploy (R3, R-MEDI-95)                                                     |
