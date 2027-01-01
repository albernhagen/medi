# Security: signed-in API and forecast page

Covers the API's sign-in middleware (`apps/api/cmd/api/middleware.go`, `routes.go`) and the web server's session handling on `/forecast` (`apps/web/app/forecast/load.ts`, `apps/web/app/sign-in/session.ts`) (MEDI-95, [ADR-0062](../architecture/adr/0062-every-api-route-needs-sign-in.md)). The token checks themselves are in [sign-in.md](sign-in.md).

## Entry points

| Entry point                              | Who can reach it                   | Authn/authz                                                                                                    | Note                                                                                                                     |
| ---------------------------------------- | ---------------------------------- | -------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------ |
| Every API route on `signedIn`            | Whoever can reach the API          | Firebase ID token for an invited email (`requireSignIn`)                                                       | 401, 403 or 503 before the handler runs; no provider call is made                                                        |
| `GET /health`, `GET /ping`               | Whoever can reach the API          | None                                                                                                           | Health only, no data                                                                                                     |
| Claude's sign-in and `/mcp`              | Whoever can reach the API          | Its own: [mcp-sign-in.md](mcp-sign-in.md)                                                                      | A Firebase token is refused on `/mcp`, and an MCP token on every `signedIn` route                                        |
| `/swagger/*`                             | Local API only (`cfg.IsLocal()`)   | None                                                                                                           | Not registered anywhere else                                                                                             |
| Every web portal route but the open list | Anyone who can load the web portal | `medi_session` cookie must be there (`apps/web/proxy.ts`), renewed first with `medi_refresh` when it has ended | No session: redirect to `/sign-in` (from `/`, to `/welcome`). A made-up cookie passes here but every API call refuses it |
| `/forecast`                              | Anyone who can load the web portal | `medi_session` cookie, checked by the API on each call                                                         | No cookie, a 401 or a 403 `not_invited`: redirect to `/sign-in?next=…`                                                   |
| `/sign-in?next=…` and its action         | Anyone who can load the web portal | Next.js checks the action's Origin header                                                                      | `next` kept only as a forecast, Areas, Alerts or `/connect?…` path on this site                                          |

## Mitigations in place

- One middleware checks every route; a test walks the router and fails when a route outside the open list answers anything but 401 without a token.
- The user's ID and email reach handlers only through the request context, set after the check.
- The return path must be a forecast (`/forecast?…`), the Areas page, the Alerts page ([areas-dashboard.md](areas-dashboard.md)) or a request to connect Claude (`/connect?…`, [mcp-sign-in.md](mcp-sign-in.md)), so it can't name another host (`//host`, `https://host`); backslashes, spaces and control characters are refused because some browsers read them as part of a host. It is at most 512 characters, or 4,000 once encoded for `/connect?…`.
- The sign-in page's script reads the address's `#` part and adds it to `next` only when it is exactly `#avalanche` or `#discussion` and `next` is a forecast path, so no other text from a link gets in (MEDI-547). The server checks the result with the same return-path rule.
- The web server's emulator mode and non-Secure cookie need `MEDI_APP_ENVIRONMENT=local` and no `K_SERVICE`, the API's own rule, so `FIREBASE_AUTH_EMULATOR_HOST` set by mistake on Cloud Run can't turn them on.
- The ID token goes only from the Next.js server to the API in the `Authorization` header; logs never include it. The refresh token never goes to the API ([google-sign-in.md](google-sign-in.md)).
- In prod the API is a private Cloud Run service. The web server adds its own Google identity token in `X-Serverless-Authorization` ([ADR-0086](../architecture/adr/0086-web-sends-a-google-identity-token-to-the-private-api.md)). A 401 or 403 counts as an answer about the user only with the API's own code (`unauthenticated`, `not_invited`); any other is Cloud Run refusing the web service, shown as the API being unavailable.

- One check in front of every web route: a new page is private by default, and a test walks `app/` and fails when a route outside the open list answers without a session ([ADR-0143](../architecture/adr/0143-the-whole-web-portal-needs-sign-in.md)). The one public page is `/welcome` ([public-marketing-page.md](public-marketing-page.md)).

## Open risks

| ID         | Risk                                                                                                                  | Severity | Status    | Owner | Mitigation / next step                                                                                  |
| ---------- | --------------------------------------------------------------------------------------------------------------------- | -------- | --------- | ----- | ------------------------------------------------------------------------------------------------------- |
| R-MEDI-200 | The web server's identity token leaks and lets a caller reach the private API                                         | low      | mitigated | Andy  | Fetched and used on the server only, never logged, cached in memory; the API still needs a user's token |
| R-MEDI-95  | A failed or forged token still costs one signature check, and the API has no rate limit, so a caller can keep it busy | low      | open      | Andy  | Add a per-client rate limit before deploy (R3)                                                          |
| R2         | Invite-only check missed on a route exposes the portal (covered by `sign-in-risk-register.md`)                        | medium   | planned   | Andy  | Enforce the allowlist in one middleware; test unauthenticated access                                    |
