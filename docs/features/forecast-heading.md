# Forecast heading

The forecast page is headed with a saved area's own name, with one quiet line of facts under it (MEDI-280). Before, every point was headed with the geocoded place, so "Red Mountain Pass" opened as "Million Dollar Highway, Ouray County, Colorado, United States", with the county repeated on a line below.

## Product

- **Heading:** for a saved area, the name its owner gave it. For a place opened from search or a nearby list, the name in the link ([MEDI-488](link-place-name.md)). For any other point, the place name up to its first comma ("Million Dollar Highway"). With no place name, the coordinates.
- **Quiet line under it:** the elevation in feet ("about" when it is the approximate fallback), then the avalanche center and zone once the avalanche forecast has loaded, then the full place, each part once: "11,018 ft · Colorado Avalanche Information Center, Northern San Juan · Million Dollar Highway, Ouray County, Colorado, United States". The old separate county, state and country line is gone.
- **Browser title and top bar:** the same name as the heading, such as "Red Mountain Pass | Medi". The top bar still shows when the data was fetched.
- **Which name:** the Areas page links to `/forecast?latitude=…&longitude=…&area=<id>`. The point in the address decides whether the page is a saved area, the same way the AI summary and "Save this area" decide, so the three never disagree. The id only picks between two areas saved at the same point. An id that isn't one of the signed-in user's areas at that point (another user's, a deleted area, an area that has moved) is ignored, with no error: the page shows the user's area at the point if there is one, else the name in the link or the place name. A link with no id (an old link or a bookmark) works the same way.
- **Long names on phones:** a name over 20 characters is 28 px instead of 44 px at 700 px and narrower, so a 40-character name fits two lines at 360 px. Shorter names keep the design.md size.

To check it, run `pnpm --filter web dev`, sign in, save an area, open it from the Areas page and look at the heading, the browser tab and the top bar. Change the latitude in the address to a point you haven't saved: the heading goes back to the place.

## Architecture

- `app/areas/areas.ts`: `areaForecastPath` adds the area's id to the link. `shownArea` and `savedNameFor` pick the area: the one the link's id names when it is at the page's point, else the one at the point.
- `app/forecast/load.ts`: `areaIdInput` reads the `area` value from the address; it is only compared with the user's own ids, never sent anywhere. `loadSavedAreas` and `loadSavedName` read the user's areas once per request (React `cache`) for the page, its title (`generateMetadata` in `page.tsx`) and the top bar slot (`app/@area/forecast/page.tsx`). They never fail the page: when the areas can't be read, the page shows what it would for an unsaved point.
- `app/forecast/view.ts`: `headingName` and `fullAddress`. `avalanche-forecast.ts`: `centerAndZone`; `avalanche.tsx`: `CenterFactSlot` streams it into the quiet line, so the line never waits for the avalanche call.
- No API change: the page reads `GET /areas`, which it already called for "Save this area".
- Tests: `app/areas/areas.test.tsx` (link, choice of area), `app/forecast/view.test.ts` (heading and address), `app/forecast/avalanche-forecast.test.ts` (center and zone), `app/forecast/page.test.tsx` (quiet line, long name size), `app/areas/page.test.tsx` (page heading, title and top bar for each kind of link, against a fake API).
