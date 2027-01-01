# Official places and your own

A saved area is on an official place, or it is a place of the user's own (MEDI-842, [ADR-0355](../architecture/adr/0355-places-are-official-or-private.md)). [Official places](official-places.md) are the 287 well-known passes, peaks, ski areas and zones on a checked list, such as Wolf Creek Pass. A user's own place, called a custom place, is seen only by that user, with one exception: when two or more users save one within 1 mile of each other, Medi's owner sees a [candidate row](admin-status.md) with a name, a rounded point and a count (MEDI-848).

Before this, every saved point became a place other users were offered, often under a road's name (MEDI-347).

One in, one out: this removes the shared list, its Firestore code and the runbook for correcting a shared place's name. It adds no route, screen or data store.

## Product

Every route needs a valid sign-in token, and counts toward the per-user rate limit.

`GET /places/nearby?latitude=37.9&longitude=-107.713` answers the official places within 1 mile of the point, nearest first, at most 5. It never answers a place a user made. The [Save screen](add-a-place.md) offers these beside the user's own point:

```json
{
  "places": [
    {
      "id": "red-mountain-pass-co",
      "name": "Red Mountain Pass",
      "kind": "pass",
      "latitude": 37.898,
      "longitude": -107.713,
      "elevationFeet": 11017,
      "distanceMiles": 0.14
    }
  ]
}
```

- No place within a mile answers `{"places": []}`.
- A missing point, or one out of range, is 400 `invalid_point`.
- It makes no outside call and reads no database.

`POST /areas` ([saved areas](saved-areas.md)):

| Sent              | The area                                                                                                                                              |
| ----------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------- |
| With `placeId`    | Is official: at that place's point and elevation, under the name sent, or the official name when none is sent                                         |
| Without `placeId` | Is custom: at the point sent, with that point's elevation, under the name sent. That also holds at an official place's point, or under a name it uses |

- An unknown `placeId` is 400 `place_not_found` and saves nothing.
- An official place the user already has is 409 `place_already_saved`. The error gives the user's own name for that area.
- Renaming an area changes neither its place nor whether it is official.

### Areas saved before

The first time such an area is read, Medi decides what it is:

- **Official,** when its point is within 1 mile of an official place and its name is that place's name or one of its other names (`alsoCalled`). Case and punctuation don't count, and "Mt." is "Mount". It must be the whole name: "Wolf Creek Pass parking" doesn't count.
- **Custom** otherwise.

The area keeps its own name, point and elevation. So an old area on an official place can be up to a mile from it. Every read answers the decision, and one list saves it for at most 5 areas; the next reads save the rest. An old area with no elevation stored also gets it looked up then. Renaming an area that is not saved yet first saves the decision for its old name. If that fails (the database, or the elevation lookup), the rename fails too.

**The old `places/{placeId}` documents stay in Firestore.** No route and no job reads or writes them. They hold a name, kind, point, elevation and time, and no user.

## Architecture

- **Official places** (`apps/api/internal/officialplaces`): `Nearby` answers the route, `Get` finds a place by ID, and `Named` finds the one within a mile that goes by a name.
- **Areas** (`apps/api/internal/areas`): `Area.Link` is official, custom, or undecided for an area from before. `Create` sets it; `List`, `Get` and `Rename` decide an undecided one and save that with `Store.SetPlace`. The `Places` port is adapted from the list by `officialAreaPlaces` in `cmd/api/areas.go`.
- **Stored fields** (`apps/api/internal/areas/firestoreareas`): `official` on `users/{uid}/areas/{areaId}`, and `placeId` only when it is true. A document without `official` is undecided, and its `placeId` is ignored.
- **Shared rules** (`apps/api/internal/placeregistry`): the name, kind, point and distance rules of every place. Its name is from when it kept the shared list.
- **Route**: `apps/api/cmd/api/nearbyplaces.go`, on the `signedIn` group.
- Tests: `internal/officialplaces/officialplaces_test.go`, `internal/areas/areas_test.go`, `internal/areas/firestoreareas/firestoreareas_test.go`, `cmd/api/areas_test.go` (also that a custom place changes no route's answer to another user), `cmd/api/nearbyplaces_test.go`.
