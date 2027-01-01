# Official places

Medi holds a checked list of 287 well-known places: ski areas, highway passes, peaks, and touring and sledding zones (MEDI-840, [ADR-0336](../architecture/adr/0336-official-places-in-a-checked-in-file.md)). Each has its official name, the other names people use for it, a point and an elevation. The [save screen](add-a-place.md) offers the ones within a mile, and after a save the ones within 25 miles. [Place search](place-search.md) lists the ones that match first. An area can be [on one](place-registry.md). A new user picks a first area [from the list](official-places-picker.md).

One in, one out: the `GET /places/official` route came first, and then replaced the list of places users shared (MEDI-842).

## Product

The list covers Colorado, Utah, Wyoming, Idaho, Montana, New Mexico, Washington, British Columbia and Alberta.

`GET /places/official` needs a valid sign-in token and counts toward the per-user rate limit. It answers every place, in the file's order:

```json
{
  "places": [
    {
      "id": "red-mountain-pass-co",
      "name": "Red Mountain Pass",
      "alsoCalled": [],
      "kind": "pass",
      "latitude": 37.898,
      "longitude": -107.713,
      "elevationFeet": 11017,
      "region": "San Juans",
      "state": "Colorado",
      "country": "US"
    }
  ]
}
```

With `latitude` and `longitude` it answers only the places within `radiusMiles` in a straight line, nearest first, each with its `distanceMiles`. `radiusMiles` is 25 when left out, and at most 100. For example, `GET /places/official?latitude=37.9&longitude=-107.7&radiusMiles=10`.

- No place in range answers `{"places": []}`.
- Only one of `latitude` and `longitude`, or a point out of range, is 400 `invalid_point`.
- A `radiusMiles` that is not a number above 0 and at most 100 is 400 `invalid_radius`, with or without a point. A valid one without a point changes nothing.
- It makes no outside call and reads no database.

## Architecture

- **The list** is `apps/api/internal/officialplaces/places.yaml`, built into the API binary, so the mock stack has it too. It changes only by pull request.
- **Domain** (`apps/api/internal/officialplaces`): `Load` reads and checks the list, `All` and `Near` answer the route, `Search` finds places by name for the [place search](place-search.md), `Nearby`, `Get` and `Named` serve [places near a point and saved areas](place-registry.md), and `Check` compares one place with live lookups behind the `Lookups` port. The API doesn't start with a list that is wrong, and a test fails first.
- **Route**: `apps/api/cmd/api/officialplaces.go`, on the `signedIn` group.
- **Checking command**: `apps/api/cmd/officialplaces` adapts the location lookup and the place search to `Lookups`. The [runbook](../runbooks/official-places.md) says how to run it and how to add a place.

| Field                   | Rule the file is checked against                                                                                                           |
| ----------------------- | ------------------------------------------------------------------------------------------------------------------------------------------ |
| `id`                    | Lower-case letters, digits and hyphens, ending in the state's code, such as `alta-ut`. Unique. Never changed, never used for another place |
| `name`                  | 1 to 60 plain characters                                                                                                                   |
| `alsoCalled`            | Other names people search by, by the same rule. `[]` for none                                                                              |
| `kind`                  | One of: peak, pass, ski area, town, trailhead, lake, other. A touring or sledding zone is `other`                                          |
| `latitude`, `longitude` | Inside a box round the state, which catches a wrong digit or a lost minus sign                                                             |
| `elevationFeet`         | Above 0 and at most 20,400                                                                                                                 |
| `region`                | The name of one of the state's [mountain regions](mountain-regions.md)                                                                     |
| `state`, `country`      | One of the nine states and provinces in full, and `US` or `CA`                                                                             |

A ski area's point is on its slopes, at or above the base area and usually between base and mid-mountain. `elevationFeet` is the ground height at that point, not the resort's published base elevation. The live check accepts an elevation within 300 ft of the looked-up height, so an entry it has not corrected can differ from the ground by that much and may still be a published figure.

## Sources, and what was checked on 2026-12-31

Names are meant to follow the US Geographic Names Information System and the Canadian Geographical Names Database; a ski area has the name it uses itself. Points and elevations were first written from general knowledge, one by one, because the build could not reach a lookup service. A session with network access then checked all 287 entries against live services, and 27 were corrected. No list was copied from OpenStreetMap. A correction may take its point from there, and Medi already credits it.

| What                                                    | Checked against                                                                             | Result                                                                                                                                                                                                      |
| ------------------------------------------------------- | ------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| The region of the 234 US places, before 7 of them moved | US Census county shapes (npm package `us-atlas` 3.0.1) and the counties in the region table | 225 points are in a county of their region. The other 9 are just outside: 8 passes or ski areas on or near a county line, and Kelly Canyon in Idaho                                                         |
| 49 ski areas                                            | The points in the npm package `liftie` 4.5.1                                                | 37 agree within 1.5 miles. The other 12 differ; there `liftie` often has the nearest town                                                                                                                   |
| Every elevation                                         | The US Geological Survey's elevation service (EPQS) at each point, Canada included          | 15 entries got the height it gave: 13 at the point they had, and Grand Mesa and Boulder Mountain (Utah) at a corrected point. The others were kept                                                          |
| Every name and point                                    | OpenStreetMap, through a Nominatim search for each name and other name                      | 14 points moved, by up to 5.4 miles. 24 entries have no feature of their name within 1 mile and were kept after a review by hand: the [runbook](../runbooks/official-places.md#known-exceptions) lists them |
| Every name                                              | The two official name registers                                                             | **Not checked**                                                                                                                                                                                             |

The live check did not run `cmd/officialplaces check` itself: Photon, the place search that command uses for names, could not be reached, so Nominatim stood in for it. Both search OpenStreetMap's data. Two results to know about:

- Crowsnest Pass (Alberta) is approximate: the highway at the provincial border. The map has no pass feature there.
- Jackson Hole is at 7,985 ft, the ground at its point. The benchmark site at the same point in `config.yaml` says 2,550 m (8,366 ft), and nothing ties the two together.

Tests: `internal/officialplaces/*_test.go`, `cmd/api/officialplaces_test.go`, `cmd/officialplaces/main_test.go`.
