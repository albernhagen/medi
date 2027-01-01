# Security: official places and a user's own

Covers `GET /places/nearby`, the `placeId` field of `POST /areas`, the decision about old areas on read, and the old Firestore collection `places` (MEDI-842, [ADR-0355](../architecture/adr/0355-places-are-official-or-private.md)). [Official places](official-places.md) covers the list itself.

**Nothing a user saves is shown to another user**, except what the owner sees of a spot two or more users saved: a name, a rounded point, an elevation and a count ([admin status](admin-status.md), MEDI-848). Before MEDI-842 the point of every saved area became a place that any invited user could find nearby.

## Entry points

| Entry point                     | Who can reach it           | Authn/authz                                                              | Note                                                                                                  |
| ------------------------------- | -------------------------- | ------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------- |
| `GET /places/nearby`            | A signed-in, invited user  | The sign-in middleware (ADR-0062) and the per-user rate limit (ADR-0093) | Two numbers in; answers from the list in the binary. No database, no outside call                     |
| `POST /areas` with `placeId`    | A signed-in, invited user  | Same; the area is written under the caller's own `users/{uid}`           | The ID is only compared with the IDs on the list. It never becomes part of an address                 |
| `POST /areas` without `placeId` | A signed-in, invited user  | Same                                                                     | Writes the caller's own area and nothing else                                                         |
| Old `places` documents          | Anyone with the project ID | `firestore.rules`: deny every read and write                             | No code reads or writes them. They hold no user ID. Some hold a name a user typed (before 2026-12-31) |

## Mitigations in place

- **Private by where it is stored.** A custom place is fields on the user's own area document, under `users/{uid}`. There is no list of them to leak. `cmd/api/areas_test.go` compares another user's answers before and after one is saved.
- **The refusal of a second save names only the caller's own area.** It says nothing about other users' areas.
- **Old shared IDs stay inside.** An area from before holds the ID of an old shared place. The adapter drops it on read, so no answer carries it.
- **Bounded work.** The list holds at most 500 places. Deciding old areas writes at most 5 a list, each at most once, on the caller's own documents.

## Open risks

| ID           | Risk                                                                                         | Severity | Status | Owner | Mitigation / next step                                |
| ------------ | -------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ----------------------------------------------------- |
| R-MEDI-347   | An old shared place can hold rude or misleading text that other users see                    | low      | closed | Andy  | Closed by MEDI-842: no route reads the old places     |
| R-MEDI-347-2 | Shared places only grow, and a full band of more than 200 would hide some from nearby search | low      | closed | Andy  | Closed by MEDI-842: no place is added to the old list |
