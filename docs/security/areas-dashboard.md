# Security: areas dashboard

Covers the `/areas` page, its add form's server action and the forecast page's "Save this area" link (MEDI-97, [ADR-0070](../architecture/adr/0070-areas-dashboard-after-sign-in.md)). The API routes behind them are in [saved-areas.md](saved-areas.md).

## Entry points

| Entry point                       | Who can reach it                  | Authn/authz                                                                            | Note                                                                                           |
| --------------------------------- | --------------------------------- | -------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------- |
| `GET /areas` page (web server)    | Anyone who can reach the web site | `medi_session` cookie; none, or one the API refuses, redirects to sign-in              | Rendered on the server; the browser never calls the API (ADR-0032)                             |
| Add form server action            | Anyone who can reach the web site | The same cookie, sent by the server to `POST /areas`; Next.js checks the `Origin`      | Values cut to 200 and 64 characters and checked before the API is called                       |
| Rename and delete server actions  | Anyone who can reach the web site | The same cookie, sent to `PATCH` and `DELETE /areas/{id}`; Next.js checks the `Origin` | The id must match `[A-Za-z0-9_-]{1,100}` before it joins a URL; the name is checked as for add |
| Sign-in return path `next=/areas` | Anyone, in a link                 | n/a                                                                                    | Only `/areas` or `/areas?…` on this site, with no backslash, space or control character        |

## Mitigations in place

- **No open redirect.** The return path still only names this site: it must be exactly `/areas`, start with `/areas?` or `/forecast?`, and parse to that path on this origin. `//host`, `https:` and `/areas/../x` are ignored.
- **The user is the token's.** The action sends only a name and a point; the API takes the user from the verified token.
- **No path tricks (MEDI-98).** The area id comes from the browser, so the web server only puts an id of letters, digits, `_` and `-` into the API's path; `..` or `a/b` is treated as an area that doesn't exist. The API still checks that the area is the token user's.
- **Untrusted answers.** The API's areas are checked field by field and capped (100 areas, 200-character text) before they are shown; React escapes the text.
- **Bounded waits.** The list waits at most 10 seconds and a create at most 20, so a hung API can't hold a request open. The button can't be pressed again while a save runs.

## Open risks

| ID        | Risk                                                                                                                        | Severity | Status | Owner | Mitigation / next step                                                    |
| --------- | --------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------------------- |
| R-MEDI-97 | A signed-in user can post the add form in a loop from a script; each new point may cost a location lookup (see R-MEDI-96-2) | low      | open   | Andy  | The per-client rate limit owed before deploy (R3, R-MEDI-95); 25-area cap |
