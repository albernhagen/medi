---
title: Save opens one screen with one main button, and Medi picks the shared place unless elevation makes it a real choice
status: proposed; one save action for the place and its nearby places, and the rules for a nearby place, superseded by ADR-0248; its shared places that users saved, and the rename after a save, superseded by ADR-0355; which place Medi picks and when it asks, superseded by ADR-0387
date: 2026-12-31
---

# ADR-0241: Save opens one screen with one main button, and Medi picks the shared place unless elevation makes it a real choice

Supersedes [ADR-0210](0210-add-a-place-in-three-steps.md), and one rule of [ADR-0217](0217-shared-places-take-the-lookups-name.md): where the sheet starts for a place picked by name.

## Context

ADR-0210 made every Save open a sheet with three steps. A new user found it hard to follow (MEDI-664): up to four buttons at once, no clear moment to press Save, and a first question, "use this place" or "save as a new place", with nothing to decide by.

## Decision

- **One screen, "Save this area", with two buttons, Cancel and Save area.** It holds the name, a "Forecast for" choice when there is one, and the elevations. `docs/features/add-a-place.md` has the words.
- **Medi picks the shared place** (a place any user saved, kept in one list). For a place picked by name: the nearest one of that name within 1 mile, else one closer than 0.1 mile, else a new place. For a point pressed on a map: one closer than 0.1 mile, and a new place when none is within 1 mile.
- **It asks only when elevation can differ:** a point pressed on a map with the nearest shared place 0.1 to 1 mile away. Both choices show their elevation.
- **The name in the field is the area's name, also on a shared place.** `POST /areas` names an area on a shared place after that place, so the web server renames the area right after when the names differ. Only the user sees the area's name; the shared place keeps its own.
- **Save area never needs a look-up.** A part whose data is missing is left out, and the area then follows the place's own elevation.
- **Nearby ski areas, passes and peaks leave the screen.** A follow-up offers them after the save. The save action and its rules for them (ADR-0210) stay for that.

Kept from ADR-0210: the native `<dialog>` in the page, one server action that saves, and the one-press save without JavaScript.

## Consequences

- A save takes two presses, and 3 to 5 API requests before the new area's forecast page. ADR-0210's took up to 5 with nothing ticked.
- The rename can fail after the area is saved. The screen then says the name wasn't confirmed and offers only the area's forecast, where Rename is.
- A place picked by name can now sit on a shared place of another name, at most 0.1 mile away, such as Wolf Creek Pass on "US 160". It keeps the picked name.
- A point pressed within 0.1 mile of an area the user already has can't be saved as a second area there. The save is refused by name.
- Next.js runs one server action at a time, so a save pressed during a look-up waits for that look-up to end or time out.

## Alternatives considered

- **Let `POST /areas` take a name with a `placeId`.** One request fewer and no half-done save, but it changes the API, which MEDI-664 rules out. ADR-0217 turned it down because a name could sit on the wrong point; here the user sees the name beside the place they save.
- **Keep the steps with fewer buttons.** Still no single moment to save.
