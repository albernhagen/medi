# Pick a first area from Medi's list

A user with no saved areas picks their first one from Medi's checked list of well-known places, its [official places](official-places.md), on the Areas page (MEDI-845). One press on a place opens the [Save sheet](add-a-place.md) with everything filled in.

One in, one out: it replaces the "Find a place" box as the first thing on the empty Areas page. The box moved behind one link, for a place that isn't on the list.

## Product

Under "Where do you ride?", in this order:

1. **Filter by name.** Typing narrows the list to the places whose name, or another name people use, holds every typed word. Capital letters, accents and punctuation don't matter. A line under the box says how many match, or that none does and what to do. Nothing is asked of Medi while typing.
2. **The list,** by state or province, then mountain range, then name, each A to Z. Each place shows its kind and elevation: "Pass, 11,017 ft", or "Pass, 3,358 m" for an account on [metric](unit-choice.md) (MEDI-899). A touring or sledding zone is a "Riding area".
   - On a phone the states and provinces start closed, each with its number of places. On a wider screen they start open, and the list scrolls in a box of its own beside or above the map.
   - Typing in the filter opens every state that has a match. Clearing it puts them back as they started.
3. **The map,** with a pin for each place, whatever the filter says. It is the [Areas map](areas-map.md) with the same base map, zoom buttons and danger colours, and a touch rule like it: a tap within 22 px of a pin presses it, and the nearest wins. A press anywhere else does nothing.
4. **"Somewhere else? Search the whole map or drop a pin"** opens `/areas?place=custom`: the place search and the map where any spot can be pressed ([areas dashboard](areas-dashboard.md)). "Back to Medi's list of places" leads back.

A press on a row or a pin opens the Save sheet on that place. The sheet says "Official Medi place", and the area is saved on the place itself, with its point and elevation.

| When                              | What shows                                                                                   |
| --------------------------------- | -------------------------------------------------------------------------------------------- |
| The list can't be read            | The search box and the map for any place, with one sentence saying so                        |
| The avalanche zones are late      | The list at once, with "Loading the map." in the map's place                                 |
| No WebGL, or no base map          | The list, and the plain map with the same pins                                               |
| No JavaScript                     | `/areas-table` with the search box, as before                                                |
| No connection, from the kept copy | The heading without the list and the map: they need Medi ([offline pages](offline-pages.md)) |

On the plain map the Tab key passes the pins by, because each has a row in the list.

To check it: `docker compose up --build`, sign in with an account that has no areas ([mock data](mock-data.md)), and press a place at 360 px and 1280 px wide in both themes.

## Architecture

- **Domain** (`apps/web/app/areas/official-places.ts`): the `OfficialPlacesSource` port, the groups (`groupPlaces`), the filter (`matchingPlaces`) and the sentences. No React or network code.
- **Adapter** (`getOfficialPlaces` in `apps/web/lib/medi-api-client.ts`): `GET /places/official` with no point, 5-second timeout. One odd place, no places or more than 1,000 make the answer unreadable.
- **Page** (`app/areas/page.tsx`): asks for the official places once per load, alongside the list of areas. With no areas they are this screen's list; otherwise, and at "Somewhere else", they are the [Areas map's open dots](areas-map.md) (MEDI-847).
- **Screen** (`official-picker.tsx`, `official-places.css`): a client component. The list holds the filter and which states are open; the map is apart and memoised, so a key pressed in the filter doesn't redraw 287 pins. Which states start open is set in the browser, because the server can't know the screen's width.
- **Map:** the shared `ZoneMap`. Left without `lookup` and `save`, it takes presses on pins only. A pin with `listed` is not a Tab stop.
- **Save:** the sheet gets the place as `official`, so it asks the API for nothing until Save area, which sends the `placeId`.
- Tests: `official-places.test.ts`, `official-picker.test.tsx`, `page.test.tsx`, `request-count.test.tsx`, `lib/official-places-client.test.ts`, and `e2e/official-places.spec.ts` in a [real browser](browser-tests.md). Security: [areas map](../security/areas-map.md).
