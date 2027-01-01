# Security: alert choices

Covers `GET /areas/alert-choices`, `PUT /areas/alert-choices`, `PUT /areas/{id}/alert-choices` and the `alertChoices` field on the area document (MEDI-582, [ADR-0250](../architecture/adr/0250-alert-choices-on-the-area.md), [feature](../features/alert-choices.md)).

## Entry points

| Entry point                     | Who can reach it          | Authn/authz                                                                       | Note                                                             |
| ------------------------------- | ------------------------- | --------------------------------------------------------------------------------- | ---------------------------------------------------------------- |
| `GET /areas/alert-choices`      | A signed-in, invited user | The sign-in middleware (ADR-0062); the user ID comes only from the verified token | Reads the caller's own areas                                     |
| `PUT /areas/alert-choices`      | A signed-in, invited user | The same                                                                          | Writes only the documents found under the caller's `users/{uid}` |
| `PUT /areas/{id}/alert-choices` | A signed-in, invited user | The same                                                                          | Another user's area is 404, and is not created by the write      |

## Mitigations in place

- **Bounded data.** Only the eight known alert types, two switches each and two whole numbers inside fixed limits are stored: no free text. Bodies are at most 4 KB, and an unknown field is refused. A refused body changes nothing.
- **No email or phone number is stored here.** The choices say only which channel; the address stays with the account.
- **Deleted with the area.** The choices are a field of the area's document, so none are left behind.

## Open risks

| ID         | Risk                                                                                                                                                 | Severity | Status | Owner | Mitigation / next step                                                                           |
| ---------- | ---------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------------------------------------------ |
| R-MEDI-582 | An invited user can call `PUT /areas/alert-choices` in a loop. Each call writes up to 25 documents, so it can use up the day's free Firestore writes | low      | open   | Andy  | The per-user rate limit (ADR-0172) allows 140 requests a minute; only invited people can sign in |
