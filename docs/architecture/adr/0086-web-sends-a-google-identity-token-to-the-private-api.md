---
title: The web server sends a Google identity token with every call to the private API
status: proposed
date: 2026-12-27
---

# ADR-0086: The web server sends a Google identity token with every call to the private API

## Context

In prod the API is a private Cloud Run service. Only the web service's account may invoke it, and Cloud Run checks that before the API's code runs. The user's Firebase token (ADR-0062) is still needed: it says who the user is. Cloud Run reads `Authorization` for its own check, so the user's token can't share that header.

## Decision

- **Two tokens on every call.** `Authorization: Bearer <Firebase token>` stays as it is. `X-Serverless-Authorization: Bearer <Google identity token>` is added; Cloud Run checks it and passes the call on.
- **Where the token comes from.** The metadata server: `GET http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/identity?audience=<audience>` with `Metadata-Flavor: Google` and a 3-second timeout. One adapter, `apps/web/lib/identity-token.ts`, serves `lib/medi-api-client.ts` and `getMe` in `lib/auth-client.ts`. `fetch` is passed in.
- **Cache.** In memory, per audience (at most 4), until 5 minutes before the token's `exp`. Calls made while a fetch runs share it. A token with no readable `exp` is used once and not cached.
- **Settings.** `MEDI_API_URL` is the API's run.app URL; `MEDI_API_AUDIENCE` is the token's audience (the same URL). With `MEDI_API_AUDIENCE` unset (local Compose) no header is sent and the metadata server is never called.
- **Failure.** If no token can be fetched, the API counts as unavailable: the failure is logged without any token, and no request goes to the API.
- **401 and 403.** Only the API's own `401 {"code":"unauthenticated"}` means signed out, and only its `403 {"code":"not_invited"}` means not invited. Any other, such as Cloud Run refusing the identity token or the web account, is "unavailable", on `GET /me` too.

## Consequences

- The Terraform that sets both variables and grants the invoker role is written separately, by hand.
- A metadata server outage makes every API call unavailable; there is no fallback to an unauthenticated call.
- The API's Go code is unchanged.
