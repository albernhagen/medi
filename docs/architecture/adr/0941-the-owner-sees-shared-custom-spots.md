---
title: The owner sees a coarse row for a custom spot two or more users saved
status: proposed
date: 2027-01-01
---

# ADR-0941: The owner sees a coarse row for a custom spot two or more users saved

Amends [ADR-0355](0355-places-are-official-or-private.md), which says no other user can read a custom place, and the custom-place wording of [ADR-0387](0387-the-save-screen-says-official-or-custom.md), "Only you see it". Ticket MEDI-848.

## Context

The official list only grows when someone knows what is missing. Custom places are private, so nobody learns that several people follow the same unlisted spot.

## Decision

- The owner's Admin page lists spots that two or more users saved as custom places within 1 mile of each other.
- A row is the most common name, the middle point to 2 decimals, the median elevation to 100 ft and the number of users. Never a user ID, email or saved point. At most 50 rows.
- A name with 7 or more digits is not used, because it may be a point: Medi names an unnamed pin by its coordinates. With no other name, the row says "Unnamed spot".
- The Save screen no longer says only the user sees a custom place. The note under the name says other users don't, and that the owner may see the name and a rough location once someone else saves a spot within a mile. The other lines on the screen only say that the place is custom.
- It is worked out on each read from the saved areas, at most 2,500 of them. Nothing new is stored.
- It is part of `GET /admin/status`, behind the owner check. Claude's `get_admin_status` does not get it.
- Adding a place to the official list stays a pull request on the data file.

## Consequences

- One user's typed name can reach the owner, once another user saves a spot within a mile. With few users the owner can often guess who saved it.
- Every load of the Admin page reads every saved area.
- A row stays after its spot is added to the official list.
- Places saved before this were saved under "Only you see it" ([R-MEDI-848-2](../../security/risks/R-MEDI-848-2.md)).
- A place name that holds 7 or more digits for another reason, such as a road and mile number, is not used either.

## Alternatives considered

- **Rows without names.** The owner would have only a point, and often could not tell which spot people mean.
- **A stored count kept on each save.** A second store that can drift, for a list one person reads now and then.
- **A route of its own.** One more entry point with the same owner check, for one list on the same page.
