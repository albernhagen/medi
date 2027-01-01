# Adding a place

Every Save opens one screen, "Save this area", with one main button (MEDI-664). Once the area is saved, the sheet says so and offers the official places nearby as extras (MEDI-665, MEDI-846). It replaces the three-step sheet of MEDI-349, which a new user found hard to follow.

One in, one out: the first screen replaces the three steps with their Back, Skip, Next and Save buttons, and the saved screen replaces the "Check what was saved" result for a partly saved area. The one-press save stays only for a browser without JavaScript. Three cases, each of which says whether the place is official or custom, replace six rules for which place is saved (MEDI-846).

## Product

- **Where it opens:** "Save this area" on a forecast page (a search result opens that page), Save on the card of a place clicked on a map, and Save in a forecast's nearby place list.
  - Also a press on a row or a pin in the list a user with no areas [picks their first one from](official-places-picker.md) (MEDI-845). The place and its elevation are known then, so the sheet looks nothing up and asks nothing.
- At the foot of a phone's screen, in the middle of a wider one. Nothing is saved until Save area. Cancel or Escape closes it.
- **Buttons:** Cancel and Save area. They stay in view while the fields scroll.

From top to bottom:

1. **Name**, filled in with the place's name. Under it: "Only you see this name." for a save on an official place. For a custom place: "Other users don't see this name. If someone else saves a spot within a mile of yours, Medi's owner may see the name and a rough location." The area gets the name in this field. A looked-up name follows the place chosen below until the user types. A name the user picked from a search or a nearby list stays, whichever place is chosen. Under it, when there is nothing to choose, one line says which kind of place it is (next section). A looked-up name is cut at its first comma ("Red Mountain Pass", not the full address), and so is the official place's label under "Forecast for". A name the user picked or typed is never cut, and coordinates stay whole.
2. **Forecast for**, only when an official place is near but not at the point (next section).
3. **Elevations to forecast:** the place's own as a fixed line, then a ticked checkbox, "Also 12,807 ft, 1,500 ft higher", when that is at most 20,500 ft. Unticked, the area follows only the place's own. Labels, other heights and a third elevation are in [Edit elevations](forecast-elevations.md) on the area's page.

For an account that reads Medi in [metric](unit-choice.md), the sheet has metres and kilometres wherever it opens (MEDI-899): "Also 3,904 m, 457 m higher", "0.5 km from your pin", "within 1.6 km of yours". It still sends feet, and the second elevation is saved under the name "457 m above" instead of "1,500 ft above".

**Which place is saved.** Medi has a checked list of [official places](official-places.md), such as Wolf Creek Pass. Using one gives the area that place's point and elevation. Any other point is a custom place, which [no other user sees](place-registry.md), except that the owner sees a coarse [candidate row](admin-status.md) for a spot two or more users saved.

| The sheet opens for…                                                             | It shows                                               |
| -------------------------------------------------------------------------------- | ------------------------------------------------------ |
| An official place: one from Medi's list, or any link to its exact point          | "Official Medi place" under the name, and no choice    |
| A map pin, or a search or nearby-list result, within 1 mile of an official place | The "Forecast for" choice                              |
| Any other point                                                                  | "Your own custom place." under the name, and no choice |

The choice lists the official places within 1 mile, nearest first, and the user's own point last:

- "Berthoud Pass, 11,307 ft. Official Medi place, 0.3 mi from your pin."
- "Your pin, 10,940 ft. Custom place."

Most often there is one official place. Two can be near, such as Wolf Creek Pass and Wolf Creek Ski Area, 0.9 mile apart. The nearest starts chosen. For a place the user picked by name, the official place of that name starts chosen, or "Your pin" when none has it, so a place of another name is never taken for it.

**After Save area** the sheet stays open and shows the saved screen (next section). Otherwise:

- A refusal says why above the buttons, and the screen stays as it was. An official place the user already saved is refused by name, so it can't be saved twice.
- With no clear answer the area may have been saved, so the screen offers only the Areas page.

### The saved screen

From top to bottom:

1. A check mark and "Berthoud Pass is saved", then "It's on your Areas page and in tomorrow's morning email."
2. **Add nearby places too?** The official places within 25 miles that the user doesn't have, nearest first, at most 8. Each row has the name, then "Pass, 11,307 ft, 7.9 mi away", and Add. A touring or sledding zone is a "Riding area". A place counts as had when an area is on it or at its point.
3. **Done**, or "Done, 3 areas saved" once extras are added. It opens the first area's forecast page. Escape or closing the sheet does the same, also while an Add is running; Medi finishes that save.

The confirmation and Done never wait for the list. While it loads, when it is empty and when it or the user's areas don't load, there is no word of it.

**Add** saves that official place at once as an area of its own. One runs at a time; the other buttons wait. The button and its row then say what happened. Done counts only the added ones.

| Outcome                                                               | Button                    | Under the row                                            |
| --------------------------------------------------------------------- | ------------------------- | -------------------------------------------------------- |
| Saving                                                                | "Adding…"                 |                                                          |
| Saved                                                                 | a check, "Added"          |                                                          |
| The user has it by now, say from another tab; nothing was saved again | a check, "Already saved"  |                                                          |
| Refused, such as at 25 areas                                          | "Add", to press again     | The reason                                               |
| No clear answer, so it may be saved                                   | "Not confirmed", now idle | To look on the Areas page first, so it isn't saved twice |

**When data is late or doesn't load,** Save area still works:

| Missing                                  | What happens                                                                                                  |
| ---------------------------------------- | ------------------------------------------------------------------------------------------------------------- |
| Anything still loading                   | One quiet line says so. Save area saves what the screen shows                                                 |
| The official places                      | The point is saved as a custom place under the name in the field. The quiet line, then the kind line, says so |
| The elevation                            | The elevations are left out with no error, and the area follows the place's own elevation                     |
| The pin's elevation, with a choice shown | "Your pin" shows without one                                                                                  |

A save pressed during a look-up reads "Saving…" until that look-up ends, at most 15 seconds, because Next.js sends one server action at a time.

**Without JavaScript** the button saves the point in one step, named after its place ([areas dashboard](areas-dashboard.md)).

To check it: `docker compose up --build`, sign in, open a forecast that isn't saved and press Save this area, then Save area, Add and Done, at 360 px and 1280 px wide in both themes.

## Architecture

- **Domain** (`apps/web/app/areas/add-place.ts`): the `SharedPlacesSource` port for the official places near a point (the code calls them shared places), whether to ask and which one it starts on (`placeToSave`), the words of the choice (`forecastForChoices`), the elevation rows, the check on what the browser sent (`readAddPlace`, `readNearby`), the save (`addPlace`), and the places nearby: which to offer (`nearbyOfficial`), their line (`placeAbout`) and Add's save (`addNearby`).
- **An official place** is known by its point, to about a metre (`savedAt`), so a link to one needs no extra field.
- **Short names (MEDI-723):** `shortPlaceName` in `areas.ts` is the one rule, also used by the forecast heading. The stored names don't change.
- **The name:** the API keeps the name in the field, also on an official place (MEDI-842).
- **Already saved:** `savedOn` finds the user's area by its `placeId`, or at the same point. The API refuses a second save of an official place too, and Add relies on that.
- **Sheet** (`add-place-sheet.tsx`): a client component on a native `<dialog>`, which keeps focus inside and gives it back to the button. It moves focus to the heading as it opens and once the area is saved, and to the name when that is refused.
- **Saved screen** (`saved-place.tsx`): the confirmation, the rows and Done. A button that can't be pressed is marked `aria-disabled` and stays in place, so the keyboard keeps its place.
- **Openers** (`save-area-form.tsx`): `useAddPlaceSheet` stops the form's post and opens the sheet, for `SaveAreaForm` and the maps' and list's `SaveButton`. `picked` tells the sheet that the user chose the place by its name. `official-picker.tsx` opens the sheet itself and passes the place as `official`, which takes the place of the look-up.
- **Server actions** (`actions.ts`): `sharedPlacesAction` (`GET /places/nearby`), `lookupPlaceAction` (`GET /location/forecast-point`, only when the pin itself can be saved), `addPlaceAction`, then `officialNearAction` (`GET /areas` and `GET /places/official`) and `addNearbyAction` (`POST /areas`). The nearby places are asked for after the save, because Next.js sends one server action at a time. The two saves refresh no page: that would turn the page's Save into Rename and take the sheet away. For the same reason `proxy.ts` keeps Next.js from rendering the page again when it renews the session during an action. Done loads the forecast page as a whole. A signed-out user goes to sign in and back to the point's forecast.
- **Adapter** (`apps/web/lib/medi-api-client.ts`): `getSharedPlaces` (10 seconds) and `getOfficialPlacesNear` (5 seconds), where one odd place makes the answer unreadable, and `createArea` with `placeId` and `elevations`.
- **Requests:** 4 for an official place from the list, otherwise 5 or 6, with the nearby list, 1 for each Add, then the 6 of the new area's [Overview](area-views.md) ([rate limit](rate-limit.md)).
- Tests: `add-place.test.ts`, `add-place-sheet.test.tsx` (presses, on a stand-in for the DOM), `page.test.tsx`, `request-count.test.tsx`, `lib/session-renewal.test.ts`, `lib/shared-places-client.test.ts`, `lib/areas-client.test.ts`.
- The "Save this area" screen was checked in headless Firefox at 360 and 1280 px in both themes with a fake API: nothing scrolled sideways, and every control was at least 44 px tall. The saved screen was checked the same way, with a long name, an added place and a refusal; Done and Escape both opened the first area's forecast.
- Decisions: [ADR-0387](../architecture/adr/0387-the-save-screen-says-official-or-custom.md) for the choice and the places nearby, [ADR-0241](../architecture/adr/0241-save-on-one-screen.md) for the Save screen, [ADR-0248](../architecture/adr/0248-nearby-places-are-added-one-at-a-time-after-the-save.md) for the saved screen. Official places and the user's own: [ADR-0355](../architecture/adr/0355-places-are-official-or-private.md). Security: [adding a place](../security/add-a-place.md).
