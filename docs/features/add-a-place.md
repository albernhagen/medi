# Adding a place

Every Save opens a sheet with three short steps: reuse a place already on Medi, tick nearby ski areas, passes and peaks to save too, and pick elevations (MEDI-349). Andy, 2026-12-29: "Maybe there should be some onboarding for a location to pick nearby points (or ski resorts, also important!) and to also pick/suggest different elevations (maybe up to 3)."

One in, one out: the sheet replaces the one-press save on every page. That save stays only for a browser without JavaScript.

## Product

- **Where it opens:** "Save this area" on a forecast page (a search result opens that page), Save on the card of a place clicked on a map, and Save in a forecast's nearby place list.
- At the foot of a phone's screen, in the middle of a wider one. The buttons stay in view while a step scrolls. Nothing is saved until Save. Escape, or Back on the first step, closes it.
- **Back** and **Skip** are on every step, **Save** on the second and third. Skip leaves the step at its default; on the last step it is "Skip and save".

**Step 1, the place.** With shared places within 1 mile, "Already on Medi" lists them, nearest first, with name, kind, elevation and distance: "Red Mountain Pass, pass, 11,018 ft, 0.3 mi away". The first is chosen, as "Use this place". A place picked by name (a search result, or one in a forecast's nearby list) starts on "Save as a new place" instead, unless a shared place has that same name: an area on a shared place takes its name, which on a pass is often the road ([MEDI-488](link-place-name.md)). "Save as a new place" is the last choice and shows the name field. With none nearby, only the name field shows, filled in with the place's name. A note says only the user sees this name, and others see the place under its name on the map.

**Step 2, nearby places.** Ski areas, passes and peaks within 10 miles of the chosen place, ski areas first, then nearest first, at most 8, each with a checkbox.

- The API sends the 5 nearest today ([nearby places](nearby-stations-and-places.md)), so the list has at most 5, and a ski area farther away than five closer peaks isn't in it.
- A ticked place is saved as the nearest shared place within 1 mile that the user doesn't have yet, or under its own name when there is none, or when the shared place is at the very same point. The step says so.
- A ticked place the user already has isn't saved again.

**Step 3, elevations.** The place's own, with fixed feet, then "1,500 ft above" when that is at most 20,500 ft. Each has a label and, but for the first, a feet field. "Add an elevation" goes up to three in total. Medi holds no ski area's base or top elevation, so it suggests none. An area saved before this step opens follows only the place's own elevation.

**After Save** the new area's forecast page opens. Otherwise:

- A refusal says why, and the sheet stays as it was. Choosing a shared place the user already saved is refused by name, so it can't be saved twice.
- When the place was saved but a ticked one wasn't, the sheet names each one with the reason and offers only "Open its forecast".
- With no clear answer the place may have been saved, so the sheet offers only the Areas page.

**When a step's data doesn't load**, or the account is past its request limit, the step says so and can be skipped:

| Step | What still works                                                             |
| ---- | ---------------------------------------------------------------------------- |
| 1    | The name field shows, and the place is saved as a new one                    |
| 2    | The place is saved alone                                                     |
| 3    | The area follows the place's own elevation; more can be added on its page    |
| Save | When the check for shared places fails, a ticked place is saved as a new one |

**Without JavaScript** the button saves the point in one step, named after its place ([areas dashboard](areas-dashboard.md)).

To check it: `docker compose up --build`, sign in, open a forecast that isn't saved and press Save this area, at 360 px and 1280 px wide in both themes.

## Architecture

- **Domain** (`apps/web/app/areas/add-place.ts`): the `SharedPlacesSource` port, the second step's order and limit, the place the first step starts on (`defaultPlaceId`), the first elevation rows, the sentences, the check on what the browser sent (`readAddPlace`) and the save (`addPlace`).
- **Sheet** (`add-place-sheet.tsx`): a client component on a native `<dialog>`, which keeps focus inside and gives it back to the button. It moves focus to each step's heading. The elevation fields are the elevations editor's own (`ElevationRows`).
- **Openers** (`save-area-form.tsx`): `useAddPlaceSheet` stops the form's post and opens the sheet, for `SaveAreaForm` and the maps' and list's `SaveButton`. `picked` tells the sheet that the user chose the place by its name.
- **Server actions** (`actions.ts`): `sharedPlacesAction` (`GET /places/nearby`), `placesAroundAction` (`GET /places/around`), `lookupPlaceAction` (`GET /location/forecast-point`, only for a new place) and `addPlaceAction`. A signed-out user goes to sign in and back to the point's forecast.
- **Adapter** (`apps/web/lib/medi-api-client.ts`): `getSharedPlaces` (10 seconds; one odd place makes the answer unreadable), and `createArea` with `placeId`, `kind` and `elevations`.
- **Requests:** 5 for a place with nothing ticked, 15 with five ticked, then the new forecast page's 13 ([rate limit](rate-limit.md)).
- Tests: `add-place.test.ts`, `add-place-sheet.test.tsx` (presses, on a stand-in for the DOM), `page.test.tsx`, `request-count.test.tsx`, `lib/shared-places-client.test.ts`, `lib/areas-client.test.ts`.
- Checked in headless Firefox at 360 and 1280 px in both themes with a fake API: no part of the sheet scrolled sideways at any step.
- Decision: [ADR-0210](../architecture/adr/0210-add-a-place-in-three-steps.md). What a new shared place is called: [ADR-0217](../architecture/adr/0217-shared-places-take-the-lookups-name.md). Security: [adding a place](../security/add-a-place.md).
