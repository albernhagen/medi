# Notes on the models

A person can keep dated notes on how each weather model has done at one of their saved areas, such as "ECMWF ran low here in northwest flow" (MEDI-429, [ADR-0960](../architecture/adr/0960-notes-on-the-models-live-under-the-persons-area.md)). They are in the area's History tab, directly under the [forecast accuracy](forecast-accuracy.md) table. Security: [model-notes.md](../security/model-notes.md).

One in, one out: this adds a section, three API routes and a Firestore subcollection. Nothing can go for it: Medi had no place for a person's own words about a forecast. The measured scores stay, because they say how large a miss is and a note says when and why.

## Product

- **Who sees them:** only the person who wrote them. A note changes no forecast, and no AI summary, email, alert or Claude tool reads it.
- **Where:** the History tab of every saved area, also while the accuracy table is switched off, has no scores or doesn't cover the place, and when the weather forecast didn't load. A place that isn't saved has no notes.
- **The list:** each note with its date, model and text, newest date first. On one date the note written last comes first. Line breaks stay. The text is plain: `<b>` shows as typed.
- **Adding one:** "Add a note" opens a form with the date (today at the area, or an earlier day), the model and the note, up to 500 characters with a count. An area with no notes says so in one sentence and has the form open.
- **When a save fails** the words stay in the form, with the reason. With no clear answer, Medi reads the notes again to see whether the save worked, so nobody saves one twice. If the session has ended, the page stays and says to sign in in another tab.
- **Deleting one** asks first and can't be undone. Deleting the area deletes its notes, and its question says so. A note can't be edited.
- **Limit:** 100 notes an area.
- **When the notes don't load,** the section says so and the rest of the page shows.
- **With no connection** the installed app's [kept copy](offline-pages.md) of History shows the notes as they were when the page last loaded, without the buttons and the form.

To check it: open a saved area, press History, add a note for yesterday, and delete it again.

## Answers

Every route needs a sign-in (401 `unauthenticated` without one). The user comes only from the token.

| Route                                     | Body                | Success                                                           |
| ----------------------------------------- | ------------------- | ----------------------------------------------------------------- |
| `GET /areas/{id}/model-notes`             | none                | 200 `{"notes", "models", "timeZone"}`, notes as in the list above |
| `POST /areas/{id}/model-notes`            | `model, date, text` | 201, the note                                                     |
| `DELETE /areas/{id}/model-notes/{noteId}` | none                | 204                                                               |

A note is `{"id", "model", "modelName", "date", "text", "createdAt"}`. `models` are the ones a new note can be about, each `{"id", "name"}`, in the forecast's order. `modelName` is the model's ID once the forecast has dropped that model. `timeZone` is the area's.

| Problem                                                     | Answer                  |
| ----------------------------------------------------------- | ----------------------- |
| The text is empty or over 500 characters once trimmed       | 400 `invalid_text`      |
| The model is not one of the forecast's                      | 400 `invalid_model`     |
| The date is not a day written `YYYY-MM-DD`                  | 400 `invalid_date`      |
| The date is after today in the area's time zone             | 400 `future_date`       |
| The body isn't a JSON object of texts                       | 400 `invalid_request`   |
| The area, or the note, is another person's or doesn't exist | 404 `not_found`         |
| The area has 100 notes                                      | 409 `note_limit`        |
| Firestore can't be reached                                  | 503 `notes_unavailable` |

## Architecture

- **Domain** (`apps/api/internal/modelnotes`): `Note`, the rules, and the `Store` and `Areas` ports. `Areas` gives an area's time zone, or says the user has no such area. It gets the model IDs from `cmd/api`, so it doesn't import the weather package. An in-memory store for tests is in `modelnotestest`.
- **Adapter** (`modelnotes/firestoremodelnotes`): documents at `users/{uid}/areas/{areaId}/modelNotes/{noteId}`. `Add` is a transaction that also writes the area's `notesChangedAt`, so two adds at once conflict and the limit holds.
- **Deleting an area** (`areas/firestoreareas`) removes the area and its notes in one transaction. Both adapters read with `ExistsIn` and `IDsIn` of `internal/firestorerest`.
- **Routes** (`cmd/api/modelnotes.go`), on the `signedIn` group. `noteAreas` joins the areas store with the offline time zone lookup.
- **Web domain** (`apps/web/app/forecast/model-notes.ts`): the types, the `ModelNotesSource` port, the checks before a save and the words. `lib/medi-api-client.ts` is the adapter and checks the answers.
- **Web page:** `page.tsx` asks for the notes only in the History view. `model-notes-section.tsx` streams them in, `model-notes-view.tsx` is the list and the form, and `model-notes-actions.ts` has the two server actions. Nothing is revalidated after a save: the view keeps the changed list with the answer the server sent, so the browser's Back button shows it too.
- **Tests:** `modelnotes_test.go`, `firestoremodelnotes_test.go` (two adds at once, an add while the area is deleted), `cmd/api/modelnotes_test.go`, `TestEmulator_` tests against the Firestore emulator; `model-notes.test.ts`, `model-notes-view.test.tsx`, `model-notes-page.test.tsx`, `lib/model-notes-client.test.ts` and `e2e/model-notes.spec.ts`.
