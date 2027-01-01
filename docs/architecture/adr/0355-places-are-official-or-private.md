---
title: A place is official or the user's own, and nothing a user saves is shared
status: proposed; its rule that no other user can read a custom place is amended by ADR-0941 (the owner sees a coarse row for a spot two or more users saved)
date: 2027-01-01
---

# ADR-0355: A place is official or the user's own, and nothing a user saves is shared

Supersedes the shared list of places in [ADR-0135](0135-shared-place-registry.md) and its naming rule in [ADR-0217](0217-shared-places-take-the-lookups-name.md). Uses the checked list of [ADR-0336](0336-official-places-in-a-checked-in-file.md).

## Context

Every point a user saved became a place that other users were offered, under the location lookup's name. At Wolf Creek Pass that is "US 160". A name had to be corrected by hand in the database, and each user's points were visible to anyone who asked near them. Medi now has a checked list of 287 well-known places (MEDI-840), so the shared list has no job left.

## Decision

- **Two kinds of area.** An area is on an official place, or it is a custom place. A custom place is part of the user's own area document. No other user can read it, and nothing else is written for it.
- **Saving.** `POST /areas` with an official place's ID takes that place's point and elevation and keeps the name sent, or the official name when none is sent. Without an ID the area is custom, also at an official place's point or under its name: the user chose that.
- **Nearby.** `GET /places/nearby` answers official places within 1 mile, from the list in the binary.
- **Once each.** A user can't have two saves of one official place. The check is in the same Firestore transaction as the limit of 25 areas, so a double press can't pass it. The refusal is 409 `place_already_saved` and gives the user's own name for the area.
- **Stored fields.** The area document gains `official`, true or false. `placeId` is an official place's ID and is there only when `official` is true.
- **Old areas are decided on read.** A document without `official` was saved before this. When it is read, the nearest official place within 1 mile whose name, or one of whose other names, is the area's name makes it official. Otherwise it is custom. Case and punctuation don't count, and "Mt." is "Mount". The area keeps its name, point and elevation. The result is saved, at most 5 areas a list. Renaming an area that is not saved yet first saves the result for its old name, and fails when that can't be saved, so a rename never changes it.
- **The registry's store is removed.** `internal/placeregistry` keeps only the rules for a place's name, kind and point. The old `places/{placeId}` documents stay in Firestore, unread.

## Consequences

- An old area that becomes official can be up to a mile from the official point. Moving it would change its forecast and leave its stored summaries, forecast records and history at the old point.
- Two old areas near one pass with its name both become official. Neither is deleted.
- If an official place's point or elevation is corrected later, the areas saved on it keep the old values.
- A custom place has no kind (peak, pass and so on). `POST /areas` ignores the `kind` it used to take, because only the shared places used it.
- Two users who save their own points near each other get two forecasts. Two who pick the official place share one.
- Going back to the API before this change is not safe: custom places would be shared again. That code treats an area without `placeId` as unlinked. On the next read it makes a `places/{placeId}` document at the area's point, named by the location lookup, and `GET /places/nearby` offers it to every user. Roll forward instead. A deploy with many server errors in its first 10 minutes still goes back on its own. If the old code ran again, delete the `places` documents it made: [A bad release](../../runbooks/deploys.md#a-bad-release).

## Alternatives considered

- **A one-time command for the old areas.** One more step for someone to remember, with rights on the production database. Deciding on read is a lookup in memory and one write an area.
- **Decide on every read and never save it.** Less code, but renaming an old area would then link or unlink it.
- **Move an old area to the official point.** Its links, summaries and history are kept by point.
- **Keep custom places as documents with an owner.** A second store for something only its area uses.
