# Security: the name in a forecast link

Covers the `name` value of `/forecast` (MEDI-488, [feature](../features/link-place-name.md)). Anyone can write a link, so the name is untrusted.

## Entry points

| Entry point             | Who can reach it                                               | Authn/authz                                     | Note                                                                                      |
| ----------------------- | -------------------------------------------------------------- | ----------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `GET /forecast?…&name=` | Anyone can write the link; only a signed-in user sees the page | The session cookie, as for the rest of the page | Shown in the heading, the title and the pinned sub nav, and filled in as the name to save |

## Mitigations in place

- **Checked, not cleaned.** The name must pass an area name's rules: 1 to 60 characters after trimming, no control characters. Otherwise it is ignored whole.
- **Text only.** React and Next.js escape it in the page and the title. It never goes into a request to an outside service. Medi's own log lines leave it out; Cloud Run's request log holds the whole address, name included, as it already did.
- **Seen by one person.** It names only the area of the user who presses Save. No other user sees what a user saves ([ADR-0355](../architecture/adr/0355-places-are-official-or-private.md)); the owner sees only a coarse [candidate row](admin-status.md) for a spot two or more users saved.
- **Nothing is saved by opening a link.** The user presses Save and can change the name first.
- **A saved area's own name wins**, so a link can't rename a place the user knows.

## Open risks

| ID         | Risk                                                                                             | Severity | Status | Owner | Mitigation / next step                                                                                                       |
| ---------- | ------------------------------------------------------------------------------------------------ | -------- | ------ | ----- | ---------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-488 | A link can head a real forecast with a false name of up to 60 characters, such as another pass's | low      | open   | Andy  | The line under the heading still shows the point's real elevation, county and state, and Sources its full address (MEDI-706) |
