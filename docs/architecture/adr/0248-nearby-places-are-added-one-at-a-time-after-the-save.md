---
title: Nearby places are added one at a time after the save, each by its own server action, and neither save renders the page again
status: proposed; its shared places are the official ones since ADR-0355; which places are offered and what Add saves, superseded by ADR-0387
date: 2026-12-31
---

# ADR-0248: Nearby places are added one at a time after the save, each by its own server action, and neither save renders the page again

Supersedes two parts of [ADR-0241](0241-save-on-one-screen.md): one server action that saves the place and its nearby places together, and the rules it kept from [ADR-0210](0210-add-a-place-in-three-steps.md) for those places. The rest of ADR-0241 stands.

## Context

ADR-0241 took the nearby ski areas, passes and peaks off the Save screen and left them for a follow-up. That follow-up (MEDI-665) saves the place first, confirms it, then offers each nearby place with its own Add button. One action for everything can't report on each place as it is pressed.

The sheet sits beside the forecast page's Save button. Once the area is saved, rendering that page again replaces Save with Rename and Delete, and the sheet goes with it.

## Decision

- **Two saving actions.** `addPlaceAction` saves the place. `addNearbyAction` saves one nearby place and answers for that place only. The sheet sends one at a time, because the API refuses one of two saves made at once for one user.
- **Neither redirects or refreshes a page.** Done loads the first area's forecast page as a whole.
- **Renewing the session during an action doesn't render the page again.** Next.js does that when `proxy.ts` sets a cookie on an action's request. For actions, `proxy.ts` removes the internal header that tells Next.js so (`x-middleware-set-cookie`). The browser still gets both cookies, and the action still runs with the new session ([ADR-0223](0223-session-renewal-with-a-refresh-cookie.md)).
- **Add uses the nearest shared place within 1 mile that the user doesn't have**, as MEDI-665 asks, or else saves a new place. A shared place is one any user saved. When its name differs from the row's, the row says so: "Saved as US 550, 11,018 ft, 0.8 mi from Trico Peak."
- **Add saves nothing when the user already has the place:** an area at its exact point, on a shared place closer than 0.1 mile, or on a shared place within 1 mile when the area or that shared place has the row's name.
- **Add saves nothing when the user's areas can't be read.** Medi can't tell whether they have the place, and it is an extra. Save area still goes on in that case, as before.

## Consequences

- A refused Add leaves the first area and the other rows as they were.
- Each Add costs 3 API requests. ADR-0210's single save read the list of areas once for all places.
- An added area can sit up to 1 mile from the row's point, at another elevation. The row shows both.
- Two places of one name within a mile, such as a ski area and the peak above it, count as one. The second can still be saved from its own forecast page.
- When the shared places can't be read, Add saves a new place under the row's name, and can miss a copy the user has nearby.
- The header is not a documented part of Next.js. A test fails if an upgrade renames it.

## Alternatives considered

- **Reuse a shared place only when its name matches, or within 0.1 mile,** as Save area does for a place picked by name. The area would always be the place on the row, but MEDI-665 asks for the nearest within 1 mile.
- **Rename the area to the row's name,** as Save area does. The name would then sit on a point up to a mile away, and hide the difference in elevation.
- **Move the sheet out of the part of the page that changes.** It opens from three places, so each would need its own lasting parent.
