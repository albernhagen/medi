---
title: Save opens a three-step sheet; the one-step save stays for browsers without JavaScript
status: superseded by ADR-0241 (one screen)
date: 2026-12-30
---

# ADR-0210: Save opens a three-step sheet; the one-step save stays for browsers without JavaScript

## Context

[ADR-0139](0139-save-an-area-in-one-step-with-no-coordinate-forms.md) made "Save this area" one press. Since then Medi has shared places ([ADR-0135](0135-shared-place-registry.md)), named places around a point ([ADR-0206](0206-nearby-places-from-photon-reverse.md)) and up to three elevations an area ([ADR-0161](0161-derived-elevation-forecast.md)). On 2026-12-29 Andy asked for a prompt to reuse a place that is already there, and for nearby places and elevations to be offered while adding one (MEDI-349).

## Decision

- Every Save (the forecast page, the maps' card and the nearby place list) opens one sheet with three steps: the place, nearby places, elevations. `docs/features/add-a-place.md` has the words.
- The sheet is a native `<dialog>` in the page, not a route: the address stays the forecast's until the save.
- Each step asks for its data when it opens, through a server action. No new API route.
- One server action saves everything: the place first, then each ticked place one at a time, because the API refuses one of two saves made at once for one user. When all are saved, it redirects to the new area's forecast.
- A ticked place takes the nearest shared place within 1 mile that the user doesn't have yet. Without that last rule, a peak 0.8 miles from the place just saved would become a second copy of it.
- Without JavaScript the button still posts its form and saves in one step, as ADR-0139 says.

This replaces ADR-0139's "one press saves one area" where JavaScript runs. Its rules on names, coordinate forms and sign-in stay.

## Consequences

- A save takes at least three presses (Save, Next, Save) and up to 28 API requests with five nearby places ticked, against 14 before. A test in the API holds five such saves in three minutes under the per-user limit.
- The save is not atomic: the place can be saved and a ticked one refused. The sheet then names what wasn't saved and offers only the new forecast, so nothing is saved twice.
- The API suggests no elevations for a point that isn't saved, so the web server's rule (1,500 ft above) is a copy of the API's.
