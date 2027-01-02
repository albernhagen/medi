# Security: notes on the models

Covers the `/areas/{id}/model-notes` routes, the `modelNotes` subcollection and the notes section of the History tab (MEDI-429, [ADR-0960](../architecture/adr/0960-notes-on-the-models-live-under-the-persons-area.md), [feature](../features/model-notes.md)).

## Entry points

| Entry point                                                                      | Who can reach it          | Authn/authz                                                                       | Note                                                  |
| -------------------------------------------------------------------------------- | ------------------------- | --------------------------------------------------------------------------------- | ----------------------------------------------------- |
| `GET`, `POST /areas/{id}/model-notes`, `DELETE /areas/{id}/model-notes/{noteId}` | A signed-in, invited user | The sign-in middleware (ADR-0062); the user ID comes only from the verified token | Reads and writes under the caller's own `users/{uid}` |
| `addModelNoteAction`, `deleteModelNoteAction` (server actions)                   | A browser with a session  | The session cookie's token, checked by the API; Next.js checks the Origin header  | Arguments of the wrong type make no call              |

## Mitigations in place

- **Nobody else's notes.** The Firestore path starts with the token's user ID, so another person's area or note is simply not there: 404, as for one that doesn't exist. IDs are checked before they become a path, in the web server and in the API.
- **Text stays text.** React writes a note as text, never as HTML, and the API stores it as typed.
- **Never in a log.** The errors of `modelnotes` and its adapter never hold a note's text, and the API logs only those errors and the route's pattern. The web server logs a status only. Tests check both.
- **Caps.** 500 characters a note, 100 notes an area (checked in a transaction, also for adds at the same moment), 25 areas a person, and a 16 KB body. Every route counts toward the per-user rate limit.
- **No orphans.** Deleting an area deletes its notes in the same transaction.
- **On the device.** The installed app's kept copy of the History view holds the notes, like the rest of that page. Sign-out deletes it ([install-as-app.md](install-as-app.md)).

## Open risks

- [R-MEDI-429](risks/R-MEDI-429.md): a signed-in user with many notes can use up the day's free Firestore reads by loading them in a loop.
