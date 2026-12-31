---
title: Sign-in keeps the Firebase ID token in a server-side cookie, and the API's GET /me checks it against an invite list
status: proposed; its one-hour session replaced by ADR-0223
date: 2026-12-25
---

# ADR-0059: Sign-in keeps the Firebase ID token in a server-side cookie, and the API's GET /me checks it against an invite list

## Context

Medi is invite-only for about 10 friends, with Firebase and Google sign-in (brief, ADR-0001). The first test (MEDI-93) is local: a friend signs in through the Firebase Auth emulator (ADR-0034) and is let in or refused. Sign-in is a new trust boundary.

ADR-0032 says the browser never calls the API: the Next.js server does. The Auth emulator issues unsigned tokens (`alg: none`), which anyone can make, so accepting them anywhere but a developer machine would let anyone in.

The web app has no Firebase JavaScript SDK, and adding a package is the owner's call. The emulator's sign-in REST call (`accounts:signInWithIdp`) accepts a fake Google credential, so the server can sign a test account in without the SDK. The Go API has no JWT library, but Go's standard library can check an RS256 signature against Google's published certificates.

## Decision

- **The API decides who is let in.** `GET /me` reads `Authorization: Bearer <ID token>`. It checks the signature (RS256, against Google's certificates for `securetoken@system.gserviceaccount.com`, cached for their `max-age`), the issuer (`https://securetoken.google.com/<project>`), the audience (the project ID), the expiry and issue time, a subject, and a verified email. It answers 401 for a missing or bad token, 403 `not_invited` when the email is not on the list, 503 when the certificates can't be fetched, and 200 with the email otherwise.
- **The invite list is one email in `MEDI_AUTH_ALLOWEDEMAIL`**, compared without case. Empty lets nobody in. Firestore takes over in MEDI-94.
- **Emulator tokens only on a developer machine.** With `FIREBASE_AUTH_EMULATOR_HOST` set, the API accepts only unsigned tokens, and it refuses to start unless `MEDI_APP_ENVIRONMENT` is `local`, Cloud Run's `K_SERVICE` is unset and the project ID starts with `demo-`. Without the setting, unsigned tokens are refused.
- **The Next.js server holds the session.** The sign-in form posts to a server action. It signs the test account in on the emulator, calls `GET /me` with the token, and keeps the token only when the API says 200. The token goes in an HttpOnly, SameSite=Lax cookie (`medi_session`, Secure outside local use) that lasts until the token expires, at most an hour. A 403 clears the cookie and shows "not invited". Sign out clears the cookie. The page asks `GET /me` on each load, so the API stays the only judge.
- **Code layout.** `internal/auth` holds the rules (verifier, invite list, `Service`) and the `KeySource` port; `internal/auth/googlekeys` is the adapter that fetches certificates. The web app's adapters are in `apps/web/lib/auth-client.ts`; its rules in `apps/web/app/sign-in/`.

## Consequences

- A friend can be let in or refused locally with no Google account and no cloud project.
- The sign-in page asks for the test account's email itself, in place of the emulator's account picker. Real Google sign-in (M8) needs the Firebase JavaScript SDK in the browser, which then posts the ID token to a server action; `GET /me` and the cookie stay as they are.
- There is no token refresh: after an hour the cookie expires and the user signs in again.
- Other routes and the forecast page still need no sign-in (MEDI-95 adds that).
- A real deploy must leave `FIREBASE_AUTH_EMULATOR_HOST` unset and set `MEDI_AUTH_PROJECTID` to the real project; a wrong project ID fails closed (every token gets 401).
