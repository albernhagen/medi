# Full Medi logo

Each account can show the full Medi logo in the top bar instead of the clean one (MEDI-392, [ADR-0162](../architecture/adr/0162-per-account-full-logo-switch.md)). The artwork is private: the owner uploads it in Medi, and it is never in this repo.

## Product

- **Settings page.** `/settings` has the switch "Show the full Medi logo". It shows only once the owner has uploaded the artwork. The Areas page links to Settings when the artwork is there, and always for the owner.
- **The owner's upload.** The owner sees "Full logo artwork" on `/settings`: a PNG or SVG of at most 256 KB, which replaces the stored one. Anyone else never sees the form, and the API refuses them.
- **Where it shows.** With the switch on and the artwork uploaded, the top bar's wordmark on every signed-in page is the full logo. Signed out, including the sign-in page and its plate, everyone sees the clean logo. While the answer is on its way, the clean logo shows.
- **Across devices.** The switch is stored with the account, so it follows the person to every device. A new account's switch is off.

## API

| Route            | Who                           | Answers                                                                                              |
| ---------------- | ----------------------------- | ---------------------------------------------------------------------------------------------------- |
| `GET /me/logo`   | Any signed-in account         | `{"fullLogo": bool, "available": bool}`                                                              |
| `PUT /me/logo`   | Any signed-in account         | Body `{"fullLogo": bool}`; the same answer. 400 `invalid_request`                                    |
| `PUT /logo/full` | The owner (`MEDI_OWNEREMAIL`) | Body `{"data": "<base64>"}`; `{"contentType": ...}`. 400 `not_image` or `too_large`, 403 `not_owner` |
| `GET /logo/full` | An account with the switch on | The file, with nosniff and a strict CSP. 403 `full_logo_off`, 404 `no_full_logo`                     |

Every route answers 503 `branding_unavailable` when Firestore can't be reached.

## Architecture

- `apps/api/internal/branding` is the domain: the type check from the file's bytes, the size cap and who gets the artwork, behind two ports, `ArtworkStore` and `PreferenceStore`. `internal/branding/firestorebranding` implements both: the switch is the field `fullLogo` on `users/{uid}`, the artwork the document `branding/fullLogo`. `internal/branding/brandingtest` is the in-memory fake.
- The web server reads the switch for the layout's top bar (`app/settings/load.ts`) and streams the logo in. `app/brand/full-logo/route.ts` passes the artwork on from the API for the top bar's `img` element. The browser never calls the API.
- Security: [full-logo.md](../security/full-logo.md).
