# Shared places

Medi keeps one list of places shared by all users (MEDI-347, [ADR-0135](../architecture/adr/0135-shared-place-registry.md)). A saved area points at a place, so two people who save "Red Mountain Pass" can share one place. Before saving a new point, a client can ask for the places already near it. The web's [add-place sheet](add-a-place.md) reuses one within 0.1 mile or of the same name, and offers one up to a mile from a point pressed on a map (MEDI-349, MEDI-664).

The well-known places with checked names, such as Wolf Creek Pass, are another list, kept in the repo: see [official places](official-places.md).

One in, one out: this adds the `places` data store and the `GET /places/nearby` route. Nothing is replaced: Medi had no shared places before, and areas keep their own documents.

## Product

Every route needs a valid sign-in token, and counts toward the per-user rate limit.

`GET /places/nearby?latitude=37.8986&longitude=-107.7123` answers the shared places within 1 mile of the point, nearest first, at most 5:

```json
{
  "places": [
    {
      "id": "Hq2LmX8sVb1YcT9zP3kR",
      "name": "Red Mountain Pass",
      "kind": "pass",
      "latitude": 37.8986,
      "longitude": -107.7123,
      "elevationFeet": 11018,
      "distanceMiles": 0.31
    }
  ]
}
```

- No place within a mile answers `{"places": []}`.
- A missing point, or one out of range, is 400 `invalid_point`. The store failing is 503 `places_unavailable`.
- It reads only Medi's own store: no outside call.
- Nothing in the answer, and no route, says which users saved a place.

To save an area on a place, send `POST /areas` with `{"placeId": "..."}` (see [saved-areas.md](saved-areas.md)). The area takes the place's name, point and elevation. Without `placeId`, the API saves the area first, then links it to the place within about a metre of its point, or makes a new place from the point and `kind` (peak, pass, ski area, town, trailhead, lake or other, the default). The new place takes the location lookup's name, never the area's ([ADR-0217](../architecture/adr/0217-shared-places-take-the-lookups-name.md)), so Wolf Creek Pass can be the shared place "US 160, Mineral County, Colorado" while the user's area stays "Wolf Creek Pass". Because the area comes first, a save that is refused makes no place, and saving the same point twice makes one place. When the place can't be made, the area is still saved and the next read links it. An unknown `placeId` is 400 `place_not_found` and saves nothing.

- A user renaming their area changes only their area's name, never the place's. To correct a shared place's name, see the [runbook](../runbooks/rename-shared-place.md). Deleting an area leaves the place.
- An area saved before shared places existed is linked the first time it is read: to a place within about a metre of its point, or to a new one named by the location lookup ("Million Dollar Highway, Ouray County, Colorado"), never by the area's own name: the user typed that name before names were shared. One list links at most 5 such areas, so the first read stays quick; the rest are linked on the next reads.
- Place names are 1 to 60 characters, with control characters and text-direction marks stripped. Every signed-in user can see them.

## Architecture

- **Domain** (`apps/api/internal/placeregistry`): `Place`, the `Store` port and `Service` (`Get`, `NearbyPlaces`, `Create`, `AtPoint`). `NearbyPlaces` asks the store for the places in a latitude band about 1 mile wide on each side, at most 200, then keeps those within 1 mile by great-circle distance, sorts them and keeps 5. `AtPoint` finds a place within about a metre or makes one.
- **Adapter** (`apps/api/internal/placeregistry/firestoreplaces`): documents at `places/{placeId}` with `name`, `kind`, `latitude`, `longitude`, `elevationFeet` and `createdAt`, and no user ID. The band is one `runQuery` with two range filters on `latitude`, which needs no composite index.
- **Areas** (`apps/api/internal/areas`): `Area` gains `PlaceID` and `ElevationFeet`; the `Places` port is adapted from the registry by `registryPlaces` in `cmd/api/areas.go`. The `Store` port gains `LinkPlace`.
- **Route** (`apps/api/cmd/api/nearbyplaces.go`, on the `signedIn` group in `routes.go`); wired in `app.go` to the same Firestore client as the areas.
- Tests: `internal/placeregistry/placeregistry_test.go`, `internal/placeregistry/firestoreplaces/firestoreplaces_test.go` (also checks `firestore.rules` opens nothing for `places`), `internal/areas/areas_test.go`, `cmd/api/nearbyplaces_test.go`, `cmd/api/areas_test.go`.
