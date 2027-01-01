---
title: The Save screen says whether a place is official or custom, asks whenever an official one is within a mile, and then offers official places only
status: proposed; its line "Custom place. Only you see it." is amended by ADR-0941 (the line is now "Your own custom place.", and the note under the name says the owner may see it)
date: 2027-01-01
---

# ADR-0387: The Save screen says whether a place is official or custom, asks whenever an official one is within a mile, and then offers official places only

Supersedes two rules. In [ADR-0241](0241-save-on-one-screen.md): which place Medi picks by itself, and when it asks. In [ADR-0248](0248-nearby-places-are-added-one-at-a-time-after-the-save.md): which places are offered after a save, and what Add saves. The rest of both stands.

## Context

A saved area is on an official place, one of Medi's 287 checked places, or it is a custom place that only its user sees ([ADR-0355](0355-places-are-official-or-private.md)). The Save screen didn't say which. It put a pin closer than 0.1 mile to an official place on that place without a word, and a searched place on one of the same name.

After the save it offered peaks, passes and ski areas from OpenStreetMap. Add put each on the nearest official place within a mile, so a row could be saved under another name, and the row had to say so.

## Decision

- **The screen always says the kind.** At an official place's own point: "Official Medi place", and no choice. With official places within 1 mile: a choice between them and the user's point, each labelled. Anywhere else, or when the official places don't load: "Custom place. Only you see it."
- **A place is official by its point,** to about a metre. Links to a forecast need no ID, so an official search result or pin needs only to open the place's own point.
- **The choice lists every official place within 1 mile, nearest first, then the user's point.** The nearest starts chosen. For a place the user picked by name, the official one of that name starts chosen, or the user's point when none has it. One of another name isn't taken for the place the user picked (MEDI-488: saving a place under its picked name).
- **After a save it offers official places:** within 25 miles, nearest first, at most 8, from `GET /places/official`. The web server leaves out the ones the user has. When it can't read the user's areas it offers none.
- **Add sends the official place's ID.** The API refuses one the user already has, so Add no longer reads the user's areas first.

## Consequences

- Each Add costs 1 API request where it cost 3. The list costs 2 where it cost 1. A save with every offered place added is 14 requests, and was 20 with five.
- A pin within 0.1 mile of an official place now asks a question it didn't ask before.
- A mountain or ski area that isn't on Medi's list is no longer offered after a save. It is still in the forecast page's "Nearby stations and places".
- Far from every official place, nothing is offered.
- Claude's `save_area` tool can't ask, so it keeps the old rule: the official place of that name within a mile, or any closer than 0.1 mile.

## Alternatives considered

- **Offer only the nearest official place.** One line fewer, but 9 pairs on the list are within a mile of each other, such as Wolf Creek Pass and Wolf Creek Ski Area. A user who searched for one could be offered only the other.
- **Always start on the nearest official place.** One press on Save area would then put a searched peak on the pass beside it.
- **Mark official places in the link.** Every page that links to a forecast would have to pass it on, and the point already says it.
