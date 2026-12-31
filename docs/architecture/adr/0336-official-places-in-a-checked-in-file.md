---
title: Official places are a checked-in file built into the API
status: proposed
date: 2026-12-31
---

# ADR-0336: Official places are a checked-in file built into the API

Sits beside [ADR-0135](0135-shared-place-registry.md) (the shared list of places users save), which stands unchanged.

## Context

A shared place takes its name from the location lookup, so Wolf Creek Pass can be "US 160" ([ADR-0217](0217-shared-places-take-the-lookups-name.md)). Pick lists, search and maps need the well-known places under the names people know, with points and elevations someone has checked (MEDI-840). There are a few hundred, and they hardly ever change.

## Decision

- **A YAML file in the repo.** `apps/api/internal/officialplaces/places.yaml` holds the list, built into the binary. It changes only by pull request, so every change is reviewed and tested. At most 500 places.
- **A fixed ID.** Each place has a readable ID that ends in its state's code, such as `red-mountain-pass-co`. It never changes and is never used for another place, so other data can point at it.
- **A domain package with no I/O.** `internal/officialplaces` reads and checks the file and finds the places near a point. It takes its kinds, name rule and distance from `internal/placeregistry` and its regions from `internal/region`.
- **One signed-in route.** `GET /places/official` answers all places, or those within a radius of a point (25 miles unless asked, at most 100).
- **A command checks entries against live lookups.** `cmd/officialplaces check` compares each entry with the location lookup, its elevation and Photon's place search, one entry at a time. A person runs it. CI checks the file only, because tests use no network and the free services ask not to be used in bulk.
- **Names come from the official registers,** the US Geographic Names Information System and the Canadian Geographical Names Database. Points are written one by one. OpenStreetMap may be the source of a correction, but we don't copy a large part of it.

## Options not taken

- Keep them in Firestore: a second store to fill, back up and mock, for data that changes with the code.
- Mark some shared places as official: those are made by users' saves, and their IDs are random. One wrong save could change what everyone sees.
- Fetch the list from OpenStreetMap or the registers when the API starts: a call that can fail, and nobody has checked the answer.
- A Go table like `internal/region`: YAML is easier to read in review and needs no Go to edit. The parser was already in the build, through the settings library; it is now a direct dependency.
- Only the location lookup to check names: it answers the one thing nearest the point, at a pass usually the road.

## Consequences

- A correction needs a deploy.
- The answer without a point is about 65 KB. Anyone signed in can read it. It holds nothing about a user.
- The first list was written without access to a lookup service, then checked against live lookups and corrected before merge. A new entry needs the same check. [Official places](../../features/official-places.md) says what was checked.
- A file with a wrong entry stops the API from starting. The tests fail for the same reason, so it can't be merged.
