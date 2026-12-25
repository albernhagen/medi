# Security: sign-in required on every API route (MEDI-95)

Trust boundary: every API route but `GET /health` and `GET /ping` now needs a valid Firebase ID token for an invited email (ADR-0062). The token check is the one ADR-0059 describes (`sign-in.md`).

| ID          | Risk                                                                                                  | Control                                                                                                                                                             |
| ----------- | ----------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-95   | A new route is added without the sign-in check and serves data, or spends Open-Meteo calls, to anyone | Routes go on a group behind `requireUser`; `routes_test.go` walks every route and fails when one outside `openRoutes` answers without a token with anything but 401 |
| R-MEDI-95-2 | The sign-in page's return path sends a visitor to another site (open redirect)                        | `returnPath` keeps only a path on this site that starts with `/forecast?`, with no backslash or control character, at most 512 characters; anything else is dropped |

Other notes:

- Swagger (`/swagger/*`) is served only when the API runs locally (`cfg.IsLocal()`), so the route list isn't public.
- Answers from guarded routes carry `Cache-Control: no-store`, since they depend on who asks.
- The web server uses the Auth emulator and a non-Secure cookie only when `MEDI_APP_ENVIRONMENT` is `local` and `K_SERVICE` is unset, the API's rule. A cloud deploy that sets `FIREBASE_AUTH_EMULATOR_HOST` by mistake still gets a Secure cookie and no emulator sign-in.
- The token stays on the Next.js server; the browser never sees it or calls the API (ADR-0032).
- Rate limits are still open (R3).
