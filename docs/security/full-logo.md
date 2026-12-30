# Security: the full Medi logo

Covers the per-account switch, the owner's upload and the route that serves the artwork (MEDI-392, [ADR-0162](../architecture/adr/0162-per-account-full-logo-switch.md)): `apps/api/internal/branding`, its Firestore adapter `internal/branding/firestorebranding`, the handlers in `apps/api/cmd/api/branding.go`, and on the web, `/settings` and `/brand/full-logo`.

## Entry points

| Entry point                                           | Who can reach it                      | Authn/authz                                                                          | Note                                                                                                                                                               |
| ----------------------------------------------------- | ------------------------------------- | ------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `GET`, `PUT /me/logo`                                 | Every invited account                 | Sign-in; each account reads and changes only its own switch, by its token UID        | Body at most 1 KB, `fullLogo` must be a boolean                                                                                                                    |
| `PUT /logo/full`, the upload on `/settings`           | The owner                             | Sign-in, then the verified email equals `MEDI_OWNEREMAIL`; 403 `not_owner` otherwise | PNG or SVG found from its bytes, at most 256 KiB; the body is capped before it is read; a refused upload writes nothing                                            |
| `GET /logo/full`, web `/brand/full-logo`              | An invited account whose switch is on | Sign-in, then the account's own switch; 403 `full_logo_off` otherwise                | `nosniff`, `default-src 'none'; style-src 'unsafe-inline'; sandbox`; the API answers `no-store`, the web route lets the account's own browser keep it five minutes |
| Firestore `users/{uid}.fullLogo`, `branding/fullLogo` | The API's service account             | Cloud Run service account token; `firestore.rules` deny every client                 | The artwork never enters the repo                                                                                                                                  |

## Mitigations in place

- **The artwork stays private.** It is uploaded in prod and stored only in Firestore. Tests use plain placeholder images. The route serves it only to a signed-in account whose switch is on; signed out, the web route answers 404 without asking the API.
- **An SVG can't run.** The file is shown only through an `img` element, where browsers run no script and load nothing from an SVG. If someone opens the route on its own, the CSP's `sandbox` and `default-src 'none'` still stop script and loads, and `nosniff` stops a browser guessing another type.
- **The type is checked from the bytes, twice.** The API checks the upload's bytes, and checks the stored file again before it serves it. The web route passes on only `image/png` or `image/svg+xml` of at most 256 KiB.
- **Only the owner uploads**, checked in the API on the email Google verified. The web page hides the form from others, but nothing depends on that.
- **Bounded work.** The upload body is capped at the artwork's size in base64 plus 1 KiB. One artwork document, at most 256 KiB. Reads count against the per-user rate limit (ADR-0093), and the browser's five-minute private copy keeps the file from being read on every page.

## Open risks

| ID         | Risk                                                                                          | Severity | Status | Owner | Mitigation / next step                                                      |
| ---------- | --------------------------------------------------------------------------------------------- | -------- | ------ | ----- | --------------------------------------------------------------------------- |
| R-MEDI-392 | A taken-over owner account can replace the artwork that every account with the switch on sees | low      | open   | Andy  | It only ever shows as an image, with nosniff and a sandbox CSP on its route |
