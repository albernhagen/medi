# Adding a place

Every Save opens one screen, "Save this area", with one main button (MEDI-664). It replaces the three-step sheet of MEDI-349, which a new user found hard to follow.

One in, one out: the screen replaces the three steps with their Back, Skip, Next and Save buttons. The one-press save stays only for a browser without JavaScript.

## Product

- **Where it opens:** "Save this area" on a forecast page (a search result opens that page), Save on the card of a place clicked on a map, and Save in a forecast's nearby place list.
- At the foot of a phone's screen, in the middle of a wider one. Nothing is saved until Save area. Cancel or Escape closes it.
- **Buttons:** Cancel and Save area. They stay in view while the fields scroll.

From top to bottom:

1. **Name**, filled in with the place's name. "Only you see this name." The area gets the name in this field. Until the user types, it follows the place chosen below.
2. **Forecast for**, only when there is a real choice (next section).
3. **Elevations to forecast:** the place's own as a fixed line, then a ticked checkbox, "Also 12,807 ft, 1,500 ft higher", when that is at most 20,500 ft. Unticked, the area follows only the place's own. Labels, other heights and a third elevation are in [Edit elevations](forecast-elevations.md) on the area's page.

**Which place is saved.** Medi keeps one list of [places any user saved](place-registry.md), called shared places. Reusing one gives the area that place's point and elevation.

| The user…                                    | A shared place…                       | Medi…                               |
| -------------------------------------------- | ------------------------------------- | ----------------------------------- |
| picked a place by name (search, nearby list) | of that name within 1 mile            | uses it                             |
| picked a place by name                       | of another name, closer than 0.1 mile | uses it, and keeps the picked name  |
| pressed a point on a map                     | closer than 0.1 mile                  | uses it                             |
| pressed a point on a map                     | 0.1 to 1 mile away                    | asks, with the nearest chosen first |
| either                                       | none of these                         | saves a new place                   |

It asks because the two can differ in elevation: "Berthoud Pass, 11,307 ft" (0.3 mi from your pin. Best when you mean the pass itself.) or "Your pin, 10,940 ft" (Best when the spot sits higher or lower than the pass.). A forecast opened with no name in its link, such as from "Use my location", counts as a point pressed on a map.

**After Save area** the new area's forecast page opens. Otherwise:

- A refusal says why above the buttons, and the screen stays as it was. A shared place the user already saved is refused by name, so it can't be saved twice.
- When the area was saved but its typed name wasn't confirmed, the screen says so and offers only "Open its forecast", where Rename is.
- With no clear answer the area may have been saved, so the screen offers only the Areas page.

**When data is late or doesn't load,** Save area still works:

| Missing                                  | What happens                                                                              |
| ---------------------------------------- | ----------------------------------------------------------------------------------------- |
| Anything still loading                   | One quiet line says so. Save area saves what the screen shows                             |
| The shared places                        | The point is saved as a new place under the name in the field                             |
| The elevation                            | The elevations are left out with no error, and the area follows the place's own elevation |
| The pin's elevation, with a choice shown | "Your pin" shows without one                                                              |

A save pressed during a look-up reads "Saving…" until that look-up ends, at most 15 seconds, because Next.js sends one server action at a time.

**Nearby ski areas, passes and peaks** are not on this screen. A follow-up ticket offers them after the save.

**Without JavaScript** the button saves the point in one step, named after its place ([areas dashboard](areas-dashboard.md)).

To check it: `docker compose up --build`, sign in, open a forecast that isn't saved and press Save this area, at 360 px and 1280 px wide in both themes.

## Architecture

- **Domain** (`apps/web/app/areas/add-place.ts`): the `SharedPlacesSource` port, which shared place to use and whether to ask (`placeToSave`), the words of the choice (`forecastForChoices`), the elevation rows, the check on what the browser sent (`readAddPlace`) and the save (`addPlace`).
- **The name on a shared place:** the API names an area saved with a `placeId` after that place, so `addPlace` renames the area right after when the user's name is another.
- **Kept for the follow-up:** `addPlace` still takes up to 8 nearby places, `nearbyChoices` and `placeLine` list them, and `placesAroundAction` asks for them. No screen uses these today.
- **Sheet** (`add-place-sheet.tsx`): a client component on a native `<dialog>`, which keeps focus inside and gives it back to the button. It moves focus to the heading as it opens, and to the name when that is refused.
- **Openers** (`save-area-form.tsx`): `useAddPlaceSheet` stops the form's post and opens the sheet, for `SaveAreaForm` and the maps' and list's `SaveButton`. `picked` tells the sheet that the user chose the place by its name.
- **Server actions** (`actions.ts`): `sharedPlacesAction` (`GET /places/nearby`), `lookupPlaceAction` (`GET /location/forecast-point`, only when the pin itself can be saved) and `addPlaceAction`. A signed-out user goes to sign in and back to the point's forecast.
- **Adapter** (`apps/web/lib/medi-api-client.ts`): `getSharedPlaces` (10 seconds; one odd place makes the answer unreadable), `createArea` with `placeId` and `elevations`, and `renameArea`.
- **Requests:** 3 to 5, then the new forecast page's 13 ([rate limit](rate-limit.md)).
- Tests: `add-place.test.ts`, `add-place-sheet.test.tsx` (presses, on a stand-in for the DOM), `page.test.tsx`, `request-count.test.tsx`, `lib/shared-places-client.test.ts`, `lib/areas-client.test.ts`.
- Checked in headless Firefox at 360 and 1280 px in both themes with a fake API: nothing scrolled sideways, and every control was at least 44 px tall.
- Decision: [ADR-0241](../architecture/adr/0241-save-on-one-screen.md). What a new shared place is called: [ADR-0217](../architecture/adr/0217-shared-places-take-the-lookups-name.md). Security: [adding a place](../security/add-a-place.md).
