---
title: Place search answers Medi's official places first, and still answers them when the map search fails
status: proposed
date: 2027-01-01
---

# ADR-0940: Place search answers Medi's official places first, and still answers them when the map search fails

Supersedes two rules of [ADR-0114](0114-photon-place-search.md): what comes first in an answer, and that every Photon failure answers 503. The rest of it stands.

## Context

`GET /places/search` answered up to 8 results from Photon, a free search over OpenStreetMap, with passes, streets and shops mixed. Medi has its own checked list of 287 well-known places ([ADR-0336](0336-official-places-in-a-checked-in-file.md)), built into the API. A search for one of them could show it low in the list, at a slightly different point or under another name, and showed nothing at all while Photon was down.

## Decision

- **Official places first.** The query is matched against each official place's name and other names. At most 5 come back, before the map's results, which fill the answer up to 8. Each result says whether it is `official`, and an official one has its `placeId`.
- **No doubles.** A map result within 1 mile of a listed official place, and with one of its names, is left out. The whole name must match, except that a ski area's name on the map may be longer.
- **A partial answer is a 200.** When Photon fails or its daily calls are spent, the official matches come back with `mapUnavailable: true`. With none of those it is still 503 `search_unavailable`.
- **One domain package reads the other.** `internal/places` uses `internal/officialplaces` directly, without a port: the list is checked data in the binary, with no I/O to swap in a test.
- **Claude's `save_area` still looks a name up on the map only** (`SearchMap`), and saves nothing when that fails. It saves without showing a list first, so it has to see every place of that name, and 5 official places would leave room for only 3 others.

## Consequences

- The search makes no more outside calls than before. The cache holds up to 20 map results a query, not 8, so dropped doubles can be replaced.
- A town with the same name as an official ski area within a mile shows only as the official place.
- A text with more than the name, such as "alta utah", matches no official place. The map still finds it.

## Alternatives considered

- **Merge in the web app.** It would need the whole list on every page, and Claude's `find_place` would not have it.
- **A second route for official matches.** Two requests for each pause in typing, both counted toward the per-user rate limit.
- **Mark the map's results that are official, and keep their order.** It doesn't help when Photon is down or doesn't return the place.
