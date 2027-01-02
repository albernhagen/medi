# Saved areas

Each signed-in user can save up to 25 named points in the US or Canada, and list, rename and delete them (MEDI-96, [ADR-0067](../architecture/adr/0067-saved-areas-in-firestore.md)). The dashboard (MEDI-97), and later the AI summary and the daily email, are built from them. Nothing is replaced: areas weren't saved before.

## Product

Every route needs a valid sign-in token; without one it answers 401 `unauthenticated`. The user is always the token's: a user ID in the body is ignored.

| Route                | Body                                                         | Success                              |
| -------------------- | ------------------------------------------------------------ | ------------------------------------ |
| `GET /areas`         | none                                                         | 200 `{"areas": [...]}`, oldest first |
| `POST /areas`        | `{"name", "latitude", "longitude"}` or `{"placeId", "name"}` | 201, the area                        |
| `PATCH /areas/{id}`  | `{"name"}` or `{"defaultElevationFeet"}`, not both           | 200, the area                        |
| `DELETE /areas/{id}` | none                                                         | 204                                  |

`PUT /areas/{id}/elevations` and `GET /areas/{id}/elevations/suggested` set and suggest the 1 to 3 elevations an area follows; `POST /areas` takes them too. `PATCH` with `defaultElevationFeet` picks the one the Areas table and the daily email use ([area elevations](area-elevations.md)).

`GET` and `PUT /areas/alert-choices` and `PUT /areas/{id}/alert-choices` read and set which alerts the user wants for each area ([alert choices](alert-choices.md)).

`GET` and `POST /areas/{id}/model-notes` and `DELETE /areas/{id}/model-notes/{noteId}` keep the user's own notes on the weather models at an area ([model notes](model-notes.md)). Deleting an area deletes its notes.

Claude can list, compare and add a person's areas too ([Claude's area tools](claude-area-tools.md)).

An area is `{"id", "name", "latitude", "longitude", "placeName", "official", "placeId", "elevationFeet", "elevations", "defaultElevationFeet", "createdAt"}`. `placeName` is the name the location lookup gave the point when it was saved. `official` is true when the area is on one of the [official places](official-places.md), and `placeId` is then that place's ID; otherwise it is `""`, and the area is the user's own place. `elevationFeet` is the elevation of the area's point.

- **Official or custom:** with `placeId`, the area takes that official place's point and elevation, and keeps `name`, or takes the official name when it is left out. An unknown ID is 400 `place_not_found`, and an official place the user already has is 409 `place_already_saved`, with the user's name for that area in the error. Without `placeId`, the area is a custom place that only this user sees ([places](place-registry.md)).

- **Name:** trimmed, then 1 to 60 characters, with no control characters (such as a newline or tab). Otherwise 400 `invalid_name`.
- **Point:** latitude -90 to 90 and longitude -180 to 180, as on `GET /weather/forecast`; a missing one or one out of range is 400 `invalid_point`. A point outside the US and Canada is 422 `not_covered`. A lookup that fails is 502.
- **Limit:** a user with 25 areas gets 409 `area_limit` and must delete one first.
- **Not yours:** renaming or deleting another user's area, or one that doesn't exist, is 404 `not_found`.
- **Database down:** 503 `areas_unavailable`.
- A body that isn't a JSON object, or is over 4 KB, is 400 `invalid_request`. Every answer has `Cache-Control: no-store`.

## Architecture

- **Domain** (`apps/api/internal/areas`): `Area`, the `Store`, `Places` and `Locator` ports, and `Service` (`List`, `Get`, `Create`, `Rename`, `Delete`; `Get` serves `GET /areas/{id}/glance`, [area-glance.md](area-glance.md)), which applies the name, point and 25-area rules, sorts by `createdAt` and checks the user ID can be a document ID. `Create` checks the limit before the location lookup, so a full user costs no lookups. `List`, `Get` and `Rename` decide whether an area saved before MEDI-842 is on an official place ([places](place-registry.md)). `areaLocator` in `cmd/api/areas.go` adapts the cached location service to the `Locator` port, and `officialAreaPlaces` adapts the official list to the `Places` port.
- **Adapter** (`apps/api/internal/areas/firestoreareas`): documents at `users/{uid}/areas/{areaId}`. `Create` is one transaction that reads and writes `users/{uid}` (`areasChangedAt`) and checks the areas for the limit, for the same official place and, for Claude's `save_area`, for an area at the same point, so two creates at once conflict and one is tried again. `Rename` and `SetPlace` use `currentDocument.exists=true`. `Delete` is a transaction that reads the area and its [model notes](model-notes.md) and deletes them together. `Get` reads one document; a missing one is `ErrNotFound`.
- **Shared client** (`apps/api/internal/firestorerest`): request helper, tokens (`MetadataTokens` on Cloud Run, `owner` on the emulator), answer cap, `RunInTransaction` (at most 5 tries on 409 ABORTED, with a short random wait between them, ADR-0069).
- **Routes** (`apps/api/cmd/api/areas.go`, on the `signedIn` group in `routes.go`); wired in `app.go` to the same database as the invite list: the emulator when `FIRESTORE_EMULATOR_HOST` is set.
- Tests: `internal/areas/areas_test.go`, `internal/areas/firestoreareas/firestoreareas_test.go` (a fake Firestore that refuses a commit when a document it read has changed), `internal/firestorerest/firestorerest_test.go`, `cmd/api/areas_test.go`. With the emulator up: `FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/areas/firestoreareas/` checks create, rename, delete, the limit under concurrent creates and that `firestore.rules` refuse a client.
