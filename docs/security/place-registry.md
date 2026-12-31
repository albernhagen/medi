# Security: shared places

Covers `GET /places/nearby`, the `placeId` and `kind` fields of `POST /areas`, the linking of old areas on read, and the shared Firestore collection `places` (MEDI-347, [ADR-0135](../architecture/adr/0135-shared-place-registry.md)).

**Place names are visible to every signed-in user.** Since MEDI-488 a new place always takes the location lookup's name ([ADR-0217](../architecture/adr/0217-shared-places-take-the-lookups-name.md)), so a name like "Mom's cabin", or one that came in a link, is never published. Places made between MEDI-347 and MEDI-488 keep the name their first user saved. The point of every area does become a shared place. Any other invited user who asks `GET /places/nearby` near that point sees it, and sees it again as their area's name if they pick the place.

## Entry points

In short:

- **Entry point:** Shared places (`GET /places/nearby`, `places`, ADR-0135)
- **Who can reach it:** Same as the Go API ([go-api.md](go-api.md))
- **Authn/authz:** Same as the Go API ([go-api.md](go-api.md)); `firestore.rules` refuse every client read and write of `places`
- **Note:** One list of places for all users, written only by the API; place names are seen by every signed-in user, come from the location lookup (ADR-0217; places made before it can hold user text) and are capped at 60 characters with control characters stripped; no record of who saved a place; no outside call (R-MEDI-347, R-MEDI-347-2)

In detail:

| Entry point                      | Who can reach it           | Authn/authz                                                              | Note                                                                                                                                      |
| -------------------------------- | -------------------------- | ------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /places/nearby`             | A signed-in, invited user  | The sign-in middleware (ADR-0062) and the per-user rate limit (ADR-0093) | Reads only Firestore; no outside call. At most 200 documents read and 5 places answered a request                                         |
| `POST /areas` with `placeId`     | A signed-in, invited user  | Same; the area is written under the caller's own `users/{uid}`           | The place ID must be 20 letters and digits, else 400 without a Firestore call                                                             |
| `POST /areas` without `placeId`  | A signed-in, invited user  | Same                                                                     | Writes at most one shared place, only after the area's own write passed the 25-area limit, and none when a place is already at that point |
| Outbound: Firestore `places`     | The API only               | Cloud Run service account token; emulator: admin `owner`                 | Same client, timeout and answer cap as the saved areas (`saved-areas.md`)                                                                 |
| Firestore `places` from a client | Anyone with the project ID | `firestore.rules`: deny every read and write                             | `firestoreplaces_test.go` fails if a rule opens `places` or the deny-all rule changes                                                     |

## Mitigations in place

- **No record of who saved a place.** A place document holds no user ID, email or count of savers. The nearby answer carries only the place's own fields, and no route lists the areas on a place. A user can still learn that someone saved a point near them; that is the feature.
- **Bounded text.** Place names are 1 to 60 characters after control characters (newlines, tabs, NUL) and text-direction marks (U+202A to U+202E, U+2066 to U+2069, U+200E, U+200F, U+061C) are stripped, so a name can't break a log line or show text in a reversed order. The web portal must still render names as text, never as HTML.
- **Bounded reads and writes.** A nearby search reads at most 200 places. A place is made only after its area is saved, so a refused save leaves none, and a point that already has a place gets no second one: saving and deleting the same point in a loop adds nothing. Making more places means saving new points in a loop, which the per-user rate limit slows (120 requests a minute).
- **Unknown place saves nothing.** A `placeId` that names no place answers 400 `place_not_found` before the limit check, the lookup or any write.
- **Renames stay private.** A rename changes only the caller's area document; the shared place is never written after it is made.
- **Errors without personal data.** The handlers log the store's error, never the point, the name or the user ID.

## Open risks

| ID           | Risk                                                                                                                                                                                                        | Severity | Status | Owner | Mitigation / next step                                                                                             |
| ------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------------------------------------------------------------ |
| R-MEDI-347   | A place made between MEDI-347 and MEDI-488 can hold rude or misleading text its first user typed, which other invited users see near that point                                                             | low      | open   | Andy  | No new place takes user text (ADR-0217); correct an old one with the [runbook](../runbooks/rename-shared-place.md) |
| R-MEDI-347-2 | Places only grow: creating and deleting areas at new points in a loop adds a place each time, and two saves or reads of one point at once can make two places there. A full band past 200 would hide places | low      | open   | Andy  | Per-user rate limit; merging and deleting places is a later ticket; a geohash field if the list nears the cap      |
