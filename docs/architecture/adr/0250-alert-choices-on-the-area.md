---
title: Alert choices are a field on each saved area, holding only what the person changed
status: proposed
date: 2026-12-31
---

# ADR-0250: Alert choices are a field on each saved area, holding only what the person changed

## Context

People will choose, for each saved area, which alerts they get and whether by email or phone (MEDI-582). The daily email, a notifications page and a job that checks for alerts will all read the choices. The types and defaults are a first proposal and will change.

## Decision

- **The choices live on the area's own Firestore document**, `users/{uid}/areas/{areaId}`, in the map `alertChoices` ([ADR-0067](0067-saved-areas-in-firestore.md) set up those documents). Deleting the area deletes them, and whoever reads the areas gets them with no extra read.
- **Only what differs from the defaults is stored**, down to each switch and amount. No field means all defaults, so older documents need no migration.
- **`apps/api/internal/alerts` owns the types, limits and defaults** in one table. It imports nothing of Medi's. `internal/areas` imports it: until now that package imported no other Medi package, and `alerts` is the one exception because it holds only rules.
- **A `PUT` replaces all of an area's choices.** What the body leaves out goes back to its default.
- **Setting all areas is one Firestore transaction**, so a failure can't leave some areas changed.

## Consequences

- When a default changes, it changes for everyone who has not set that switch or amount to something else. That includes a person who saved the page while it showed the old default: Medi can't tell them from someone who never looked.
- A stored type or amount that stops being allowed reads as the default. It stays in the document until the next `PUT`.
- A client that does not know a newer alert type puts that type back to its default when it saves. Medi has one web client, so a new type must reach the notifications page in the same release.

## Options not taken

- **Store the full set of choices.** A changed default would then reach only people who had never saved, and every new type would need a rule for old documents anyway.
- **A separate document per area.** The daily email would read two documents an area, and a delete would have to remove both.
- **Return the choices in `GET /areas`.** One route fewer, but every page that lists areas would carry settings only the notifications page shows.
