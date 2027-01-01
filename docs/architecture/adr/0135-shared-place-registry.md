---
title: One shared list of places in Firestore, and each saved area points at a place
status: superseded by ADR-0355; naming a new place from the area was superseded first by ADR-0217
date: 2026-12-29
---

# ADR-0135: One shared list of places in Firestore, and each saved area points at a place

Extends [ADR-0067](0067-saved-areas-in-firestore.md): saved areas stay each user's own documents at `users/{uid}/areas/{areaId}`; each now also holds the ID of a shared place.

## Context

Until now every saved area was a private point. Two people who both saved Red Mountain Pass had two points a few metres apart, so they got two stored forecasts and two AI summaries for the same spot. Andy asked (2026-12-29) for a list of places: someone saving a point next to a place Medi knows should be offered that place first, while still being free to save a nearby point of their own.

## Decision

- **Collection.** A new top-level Firestore collection, `places/{placeId}`, shared by every user. Each place holds `name`, `kind` (peak, pass, ski area, town, trailhead, lake, other), `latitude`, `longitude`, `elevationFeet` and `createdAt`. It holds no user ID, and no document records who saved a place.
- **Who touches it.** Only the API, over Firestore's REST API through `internal/firestorerest`, as every other store. `firestore.rules` keeps refusing every client read and write; no rule opens `places`.
- **Layers.** A new domain package, `internal/placeregistry`, owns the rules and the `Store` port; `internal/placeregistry/firestoreplaces` is its adapter. `internal/areas` doesn't import it: it declares its own `Places` port, and `cmd/api` adapts the registry to it.
- **Nearby.** `GET /places/nearby?latitude=&longitude=` answers the places within 1 mile, nearest first, at most 5, with their distance. The adapter reads the places in a latitude band about 1 mile wide on each side (a range on one field, so no composite index), at most 200, and the domain keeps those within 1 mile by great-circle distance. It makes no outside call.
- **Saving an area.** `POST /areas` takes an optional `placeId`. With it, the area copies the place's name, point and elevation. Without it, the API saves the area, then links it to the place within about a metre of its point, or makes one from the area's name, point and kind, with the elevation from the location lookup. The place comes after the area so that a refused save leaves no place behind. The area keeps its own copy of the name, so a rename changes only the user's area.
- **Old areas.** An area saved before this change has no `placeId`. When `GET /areas` or `GET /areas/{id}` reads it, the API links it to a place within about a metre of its point, or makes one named by the location lookup (not by the area's own name, which was typed before names were shared), and saves the link, at most 5 areas a list. A failure leaves the area as it was, and the next read tries again. No hand migration is needed.
- **Names.** Place names are user text that every signed-in user can see. They are capped at 60 characters, like area names, with control characters and text-direction marks stripped.

## Consequences

- Two users can share one point, so later work can key forecasts and summaries on the place.
- Every new area at a point with no place makes a new place, so places only grow. Two saves or reads of the same point at once can leave a spare place. Deleting and merging places is a later ticket.
- A place's name is whatever its first saver typed. Another user sees it in the nearby list and, if they pick it, as their area's first name (they can rename their area).
- The nearby search reads at most 200 places in the band. With about 10 users and 25 areas each that is far more than the band can hold; at a much larger size the cap could drop places, and a geohash field would be the next step.
- The digest job reads areas directly from the store and ignores the new fields.

## Alternatives considered

- **Places as a subcollection or a field of each area.** Nothing to share: every user would still have their own copy.
- **A geohash field and prefix queries.** Scales better, but needs a second field kept in step and more code; a latitude band is enough at Medi's size.
- **A hand-run migration for old areas.** One more step someone must remember; linking on read does it with no step.
- **Record who saved each place.** It would let a user learn where other users go. Nothing needs it, so it isn't stored.
