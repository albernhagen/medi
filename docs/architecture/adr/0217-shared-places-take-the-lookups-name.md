---
title: A new shared place always takes the location lookup's name, never the area's
status: superseded by ADR-0355; where the sheet starts for a place picked by name was superseded first by ADR-0241
date: 2026-12-31
---

# ADR-0217: A new shared place always takes the location lookup's name, never the area's

Supersedes one rule of [ADR-0135](0135-shared-place-registry.md): that a new shared place is named after the area being saved. The rest of ADR-0135 stands.

## Context

Medi keeps one list of places that every signed-in user can read. Saving an area at a new point adds a place there, named after the area. MEDI-488 lets a link name the forecast page and the area saved from it, so a search result keeps its name. Anyone can write such a link. Under the old rule, text from a link would become a name every user reads.

## Decision

- **The API names every new shared place from the location lookup** (`areas.PublicName`), as it already did for areas saved before shared places existed. The name sent to `POST /areas` names only the caller's own area.
- **A place picked by name keeps that name.** The add-place sheet used to start on the nearest shared place, and an area on a shared place takes its name. For a place picked from search or a nearby list, it now starts on a shared place only when the names match, else on a new one. When a shared place is already at that exact point, the API links the area to it, so no second place is made.

Claude picked the first rule for Andy as the safer option; it is easy to change later.

## Consequences

- A shared place on a pass is often called after the road, such as "US 160, Mineral County, Colorado". A person who chooses it in the sheet gets that name for their area. [A runbook](../../runbooks/rename-shared-place.md) corrects a name by hand.
- People who pick the same pass from search share one place, because search gives them the same point. When the points differ by more than about a metre, there are now more often two places close together.
- No user can put text in front of other users through a place name.

## Alternatives considered

- **Let a chosen search result name the shared place.** Better names, but the API can't tell a search result from a typed link without asking the search service again on each save.
- **Let `POST /areas` take a name together with a `placeId`.** The area would keep its name on a shared place up to a mile away, so a name could sit on the wrong point.
