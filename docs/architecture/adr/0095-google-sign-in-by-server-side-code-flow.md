---
title: Real Google sign-in is a server-side OAuth code flow, with no Firebase browser SDK
status: proposed; its one-hour session replaced by ADR-0223
date: 2026-12-27
---

# ADR-0095: Real Google sign-in is a server-side OAuth code flow, with no Firebase browser SDK

## Context

Sign-in worked only against the local Auth emulator (ADR-0059). The deployed site needs invited friends to sign in with their real Google account, and everyone else refused. ADR-0032 keeps API calls on the Next.js server, and ADR-0059 keeps the Firebase ID token in an HttpOnly cookie that page scripts never read. The Firebase browser SDK would put the token in the browser's own storage and add a dependency.

## Decision

- **The Next.js server runs the OAuth 2.0 authorization code flow with PKCE.** `GET /sign-in/google` makes a fresh state, nonce and PKCE verifier (32 random bytes each), keeps them and the return path in HttpOnly, Secure, SameSite=Lax cookies under `/sign-in` for 10 minutes, and sends the browser to Google with scope `openid email`.
- **`GET /sign-in/callback` checks, then trades.** It compares state with the cookie, trades the code and verifier at `oauth2.googleapis.com/token` with the client secret, checks Google's ID token (issuer, audience, expiry, nonce), and passes it to Firebase Auth's `accounts:signInWithIdp`, the call the emulator path already makes. The Firebase ID token goes in the existing `medi_session` cookie, and `GET /me` decides as before. The flow cookies are always cleared.
- **The nonce sent to Google is the SHA-256 (hex) of the raw nonce.** The raw nonce stays in its cookie and goes to Firebase in `postBody`, so Firebase can check it against the token the same way it does for other providers.
- **Google's signature is not checked on the web server.** The token comes straight from Google's token endpoint over TLS (OpenID Connect Core 3.1.3.7), Firebase checks it, and the API checks the Firebase token on every request.
- **Settings come from the environment:** `MEDI_PUBLIC_URL` (the redirect URI and every redirect are built from it, never from the Host header), `MEDI_GOOGLE_CLIENTID`, `MEDI_GOOGLE_CLIENTSECRET` and `MEDI_FIREBASE_APIKEY`. On a local server with `FIREBASE_AUTH_EMULATOR_HOST` the emulator wins and both Google routes answer 404. With neither, the page says sign-in isn't set up.

## Consequences

- No new dependency and no Firebase code in the browser.
- The web server holds a secret, the OAuth client secret. Its handling is in `docs/security/google-sign-in.md`.
- The session lasts the Firebase token's hour; signing in again is one click. A refresh token is a later ticket.
- Whether Firebase accepts the hashed-nonce form for `google.com` is proved only by Andy's live check in the runbook. If it refuses, the fix is in `signInWithGoogleIdToken` alone.
