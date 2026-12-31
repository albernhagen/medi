---
title: The web server renews a session with Firebase's refresh token, kept in a second cookie for 30 days
status: proposed
date: 2026-12-31
---

# ADR-0223: The web server renews a session with Firebase's refresh token, kept in a second cookie for 30 days

## Context

A session ended after an hour. The `medi_session` cookie holds a Firebase ID token, which lasts that long, and nothing renewed it ([ADR-0059](0059-sign-in-session-and-get-me.md), [ADR-0095](0095-google-sign-in-by-server-side-code-flow.md)). Medi on a phone's home screen ([ADR-0212](0212-install-as-app.md)) would nearly always open on the sign-in page.

Firebase's sign-in call already returned a refresh token beside the ID token, and Medi dropped it. Trading it at `securetoken.googleapis.com/v1/token` gives a new ID token. Firebase keeps the refresh token valid after a trade, until the account is disabled or deleted or its tokens are revoked.

Andy confirmed on 2026-12-30 that a person stays signed in for 30 days after last use.

## Decision

- **A second cookie, `medi_refresh`, holds the refresh token.** HttpOnly, SameSite=Lax, whole site, Secure outside a local server, like `medi_session`. The web server starts to hand the browser a long-lived credential, which moves a trust boundary. Only `apps/web/proxy.ts` reads it, and a test fails when other code does.
- **It lasts 30 days and one hour from the last renewal.** The cookie is set again only when the ID token is renewed, which can be up to an hour before the person's last use. The hour makes 30 days after last use true.
- **`proxy.ts` renews before anything else runs**, for pages, `/search/places` and server actions. It renews when `medi_session` is missing or has 5 minutes or less left, sets both cookies on the response, and passes the new ID token on in the request, so the page or action behind it uses it at once.
- **Requests that set the session themselves are not renewed:** the Google routes and a form sent to `/sign-in`. A renewal there would put back the cookies that sign out clears.
- **Only a verdict on the token signs a person out.** Firebase's codes for an expired, invalid or mismatched refresh token, or a disabled or deleted account, clear both cookies and lead to sign-in with the page to come back to. A timeout, a 5xx or a bad API key clears nothing.
- **One try per request, 3 seconds at most.** When it fails, a session with minutes left goes on. One that has ended goes to sign-in, which tries once more and then shows itself, so there is no loop.
- **At most 300 renewal calls a minute, for everyone together.** Anyone can send a made-up `medi_refresh` cookie, and without a cap each one would cost a call to Firebase with Medi's API key. The count is kept in the web server's memory, and production runs one instance. Past the cap a request is treated like a failed try: no call, both cookies kept, and renewals start again the next minute.
- **Requests that arrive together each renew.** The refresh token stays valid after a trade, so none can spoil another's, and no lock or shared store is needed.
- **The API stays the judge.** It checks the ID token and the invite list on every call, as before.

This replaces the one-hour sessions of ADR-0059, [ADR-0062](0062-every-api-route-needs-sign-in.md) and ADR-0095, and the part of [ADR-0143](0143-the-whole-web-portal-needs-sign-in.md) that let server actions through untouched. They still pass without a redirect.

## Alternatives

- **Firebase session cookies** (up to 14 days): shorter than 30 days, need an admin credential on the web server, and the API would have to check a second kind of token.
- **Sessions in Firestore, with only an ID in the cookie:** a session could be ended from the server, but it adds a data store, and a read on every request, for about 10 people.
- **Refusing refresh tokens that don't look like Firebase's, instead of a cap:** Firebase doesn't document their form, and a made-up one can copy it.
- **Setting the refresh cookie on every request:** exact to the minute, but sends the credential back on every response.

## Consequences

- Someone who copies `medi_refresh` from a device can act as that person until the invite is removed or the account's tokens are revoked in Firebase. Each use can extend it: there is no outer limit (R-MEDI-581 in `docs/security/google-sign-in.md`).
- Sign out clears this browser's cookies. It does not revoke the refresh token at Firebase, which needs an admin credential.
- While Firebase's token endpoint is down, people whose hour has ended see sign-in after up to 6 seconds.
- Someone who keeps sending more than 300 made-up cookies a minute can hold off real renewals. People whose hour has ended then see sign-in, where signing in still works, and keep their refresh cookie (R-MEDI-581-3).
- The project needs Google's Token Service API (`securetoken.googleapis.com`) turned on. Without it people stay signed in for an hour, as before, and the log says `session renewal answered 403`.
