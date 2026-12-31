# Forecast heading

The forecast page is headed with a saved area's own name, with one quiet line of facts under it (MEDI-280). Before, every point was headed with the geocoded place, so "Red Mountain Pass" opened as "Million Dollar Highway, Ouray County, Colorado, United States", with the county repeated on a line below.

## Product

- **Heading:** for a saved area, the name its owner gave it. For a place opened from search or a nearby list, the name in the link ([MEDI-488](link-place-name.md)). For any other point, the place name up to its first comma ("Million Dollar Highway"). With no place name, the coordinates.
- **Quiet line under it (MEDI-706):** the elevation in feet ("About" when it is the approximate fallback), then the county and the state or province, then when Medi got the weather forecast: "11,018 ft · Ouray County, Colorado · Weather forecast from Thu, Dec 31, 2:17 AM MST (3 hours ago)" ([forecast freshness](forecast-freshness.md), MEDI-756). The avalanche center and zone are in the "Avalanche danger" section. The full place, each part once, is inside Manage for a saved area and in the footer's Sources for any other point.
- **The button beside the name:** a saved area has one Manage button, which opens Refresh, Edit elevations, Alerts (a link to the [Alerts page](notifications-page.md) at this area), Rename, Delete and the full address in place. Escape or a second press closes it and cancels an open form. While it is closed, a note that says to press Refresh has a Refresh button under it. A place that isn't saved has "Save this area" there, with Refresh beside it, and no Manage. When the saved areas can't be read, only Refresh shows.
- **Browser title:** the same name as the heading, such as "Red Mountain Pass | Medi". The name shows once on the page.
- **Which name:** the Areas page links to `/forecast?latitude=…&longitude=…&area=<id>`. The point in the address decides whether the page is a saved area, the same way the AI summary and "Save this area" decide, so the three never disagree. The id only picks between two areas saved at the same point. An id that isn't one of the signed-in user's areas at that point (another user's, a deleted area, an area that has moved) is ignored, with no error: the page shows the user's area at the point if there is one, else the name in the link or the place name. A link with no id (an old link or a bookmark) works the same way.
- **Size:** 56 px above 700 px, 28 px at 700 px and narrower, so the first screen of a phone reaches today's avalanche danger and a 40-character name fits two lines at 360 px.

To check it, run `pnpm --filter web dev`, sign in, save an area, open it from the Areas page and look at the heading and the browser tab. Change the latitude in the address to a point you haven't saved: the heading goes back to the place.

## Architecture

- `app/areas/areas.ts`: `areaForecastPath` adds the area's id to the link. `shownArea` and `savedNameFor` pick the area: the one the link's id names when it is at the page's point, else the one at the point.
- `app/forecast/load.ts`: `areaIdInput` reads the `area` value from the address; it is only compared with the user's own ids, never sent anywhere. `loadSavedAreas` and `loadSavedName` read the user's areas once per request (React `cache`) for the page, its title (`generateMetadata` in `page.tsx`). They never fail the page: when the areas can't be read, the page shows what it would for an unsaved point.
- `app/forecast/view.ts`: `headingName`, `fullAddress` and `countyAndState`. `app/forecast/area-head.tsx` draws the header; it is a client component, because Refresh and its note share one state (`useReload` in `app/reload/data-age.tsx`). `app/areas/save-area.tsx`: `ManageArea` is what Manage holds.
- No API change: the page reads `GET /areas`, which it already called for "Save this area".
- Tests: `app/areas/areas.test.tsx` (link, choice of area), `app/forecast/view.test.ts` (heading and address), `app/forecast/page.test.tsx` (quiet line, name size), `app/forecast/area-views-page.test.tsx` (Manage and Save), `app/forecast/area-head.test.tsx` (Refresh beside the note), `app/areas/page.test.tsx` (page heading and title for each kind of link, against a fake API).
