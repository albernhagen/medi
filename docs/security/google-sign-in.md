# Security: real Google sign-in

Covers the server-side Google code flow on the web server (MEDI-202, [ADR-0095](../architecture/adr/0095-google-sign-in-by-server-side-code-flow.md)): `apps/web/app/sign-in/google/route.ts`, `callback/route.ts`, `google-flow.ts`, and `exchangeGoogleCode` and `signInWithGoogleIdToken` in `apps/web/lib/auth-client.ts`. The session cookie, `GET /me` and the invite check are unchanged ([sign-in.md](sign-in.md)).

## Entry points

| Entry point                                                         | Who can reach it                            | Authn/authz                               | Note                                                                                                                                                                                                           |
| ------------------------------------------------------------------- | ------------------------------------------- | ----------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /sign-in/google`                                               | Anyone who can load the web portal          | None; it only starts a flow               | 404 unless Google settings are set and the local emulator isn't used. Return path: the same-site check (`session.ts returnPath`)                                                                               |
| `GET /sign-in/callback`                                             | Anyone who can load the web portal          | State cookie must match the query's state | 404 under the same rule. Code at most 2,048 characters, flow values at most 128; any failure keeps no session                                                                                                  |
| Outbound: `oauth2.googleapis.com/token`                             | The web server, from the callback           | Client ID and secret, PKCE verifier       | 10-second timeout; only after the state matches the caller's own cookie, so another site can't start the call in someone's browser; a person can still drive it from their own; Google's ID token at most 4 KB |
| Outbound: `identitytoolkit.googleapis.com` `accounts:signInWithIdp` | The web server, after Google's token checks | Firebase web API key (not a secret)       | 10-second timeout; the Firebase ID token at most 4 KB and kept only after `GET /me` says 200                                                                                                                   |

## Mitigations in place

- **Login CSRF and replay:** state, nonce and PKCE verifier are 32 random bytes each, new per flow, in HttpOnly, Secure, SameSite=Lax cookies under `/sign-in` that last 10 minutes and are cleared by every callback, good or bad. State is compared in constant time before the code is used.
- **Token injection:** Google's ID token must have Google's issuer, this client as audience, a future expiry, and a nonce equal to the SHA-256 of the flow's raw nonce. Firebase checks the token's signature, and the API checks the Firebase token on every request.
- **Open redirect:** every redirect is a path on this site joined to `MEDI_PUBLIC_URL`'s origin, never the Host header. The return path passes the same check as the emulator path, at the start and again at the callback. `MEDI_PUBLIC_URL` must be https (http only for localhost).
- **Secret handling:** `MEDI_GOOGLE_CLIENTSECRET` is read on the server and sent only to Google's token endpoint. It isn't in any page, redirect or log.
- **Logs:** fixed sentences and HTTP statuses or error names. Never the code, state, nonce, verifier, a token, the client secret, the API key, an email or a response body. A test checks the callback's logs for each of these.
- **Local stays local:** on a local server with `FIREBASE_AUTH_EMULATOR_HOST`, both routes answer 404, so the emulator and real Google never mix.
- **Session cookie:** the Firebase ID token goes in `medi_session`, HttpOnly, Secure, SameSite=Lax, path `/`, for at most the token's hour. A not-invited answer or any failure clears it.

## Open risks

| ID           | Risk                                                                                                                                 | Severity | Status | Owner | Mitigation / next step                                                                                                              |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------ | -------- | ------ | ----- | ----------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-202   | The OAuth client secret sits in the web server's environment; anyone who reads the service's config could act as Medi's OAuth client | medium   | open   | Andy  | Hold it in Secret Manager, readable by the web service account only (hand-written Terraform); rotate on a leak                      |
| R-MEDI-202-2 | Firebase's handling of the hashed nonce for `google.com` is proved only by the live check, not by a test                             | low      | open   | Andy  | Andy's runbook check with an invited and an uninvited account before friends use the site                                           |
| R-MEDI-202-3 | Any Google account that signs in gets a Firebase user record, invited or not; the API still refuses it on every route                | low      | open   | Andy  | Accepted for now: turning off sign-up would also stop invited friends. Delete unknown users in the Firebase console if they pile up |
