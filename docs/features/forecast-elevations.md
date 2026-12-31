# Forecast elevations

A saved area that follows more than one elevation gets a switch under its name on the forecast page, and rows of its own in the Areas table (MEDI-350, MEDI-637). Andy, 2026-12-29: "i'm curious at the pass but i'm also curious 1500ft up to where I'd skin to go ski." The API side is [area-elevations.md](area-elevations.md) (MEDI-348, [ADR-0161](../architecture/adr/0161-derived-elevation-forecast.md)). Security notes: [forecast-elevations.md](../security/forecast-elevations.md).

One in, one out: adds a switch and an editor to the forecast header, and an `elevations` field to the glance answer. Nothing went: the elevations were already held by the API with no way to see or change them in the web. MEDI-637's rows in the Areas table replace the "Snow at 2 elevations" list and the range across elevations.

## Product

### The switch

- Under a saved area's name, one segment per elevation: its label over its feet ("Pass" over "11,018 ft", "Ski line" over "12,500 ft"). The place's own elevation is first and shown by default.
- Each segment is a link. The choice is in the address, `&elevation=12500`, so it can be shared and bookmarked. The place's own has no `elevation` in the address.
- An area with one elevation shows no switch. A point that isn't a saved area shows nothing.
- The page uses the address's elevation only when the shown area follows it. Any other value (a number the area doesn't follow, text, a number out of range) shows the place's own, and the API is never asked for it.
- At 360 px the segments share the row's width and wrap their text, so the switch never scrolls sideways.

### What the choice changes

- Reloads, for that elevation: the "Right now" line, the storm headline, the 14-day strip, the hour by hour charts and their chances, and the snow by model table. The API works them out from the forecast at the place's own elevation; Medi makes no Open-Meteo call for the other elevation. A higher elevation never shows less snow than a lower one (MEDI-815).
- Leaves as they are: the avalanche danger, the forecasters' words, the stations and their distance and height against the place's own elevation, and the AI summary.
- The danger drawing marks the band the chosen elevation sits in only when the center gives band elevations. No center Medi reads gives them today, so it marks nothing.
- While a derived elevation is shown, a quiet line under the switch gives the API's note: "Worked out from the forecast at 11,018 ft. Temperature and the rain or snow line follow the height. Water and wind are the same at every elevation, because the models can't tell them apart." When the API sends no note, Medi writes the same sentence without the last clause.

### Edit elevations

- "Edit elevations" is inside the header's Manage (MEDI-706), and shows for an area with one elevation too, so more can be added. It opens in place: up to three rows of a label and feet. The first row is the place's own: its label can change, its feet can't. "Add an elevation" suggests 1,500 ft above the place. Remove takes a row out. Escape or Cancel closes it without saving.
- Medi checks the rows as the API would (at most 3; labels up to 60 characters; feet 0 to 20,500 and within 6,000 ft of the place's own) and says what to fix. The API checks again. On save the page comes back with the new switch, and the Areas page is read again.
- The [add-place sheet](add-a-place.md) offers only the place's own elevation and 1,500 ft above it. Labels, other heights and a third elevation are set here.

### Areas table

- Every area's name has its default elevation under it ([areas-dashboard.md](areas-dashboard.md)): the place's own unless the user picked another (MEDI-652, [area-elevations.md](area-elevations.md)). The area's row, its map pin, the lead sentence and sorting all use that elevation only.
- An area with more has a button in its Area cell, "1 more elevation" or "2 more elevations" (`aria-expanded`). It opens one table row per other elevation, the place's own too when it isn't the default, right under the area's: the elevation indented, "Ski line, 12,500 ft", then its own average, likely range and 7-day bar under the table's columns, in whichever column group shows.
- The API's automatic label "Place", and a label that only repeats the feet, don't show as names.
- Danger, the last 24 h, snowpack, wind and the freezing level don't vary by elevation, so those cells say "same" in quiet text. A window with no value shows a dash, and so do the three days' weather: the API works out temperature and sky at the default elevation only (MEDI-641). These rows have no danger band and no "Good snow" tag. A screen reader hears the area's name before the elevation.
- Sorting moves an area with its open rows. Which areas are open is kept in the tab's session storage (`medi.areasOpen`), or until the page closes when storage is blocked.
- No button and no rows show while the glance loads, after it fails, or when its weather has no numbers.
- On `/areas-table`, the page for browsers without JavaScript, every row is open and there is no button.
- It costs no Open-Meteo call: the glance works the other elevations out from the same stored forecast it already reads, in the same request.
- The daily email uses the default elevation too ([daily-digest.md](daily-digest.md)).

## Architecture

- **API** (`apps/api`): `weather.TodayService.GetToday` takes the other elevations and returns `Today.AtElevations`, their snow, good-snow numbers and thaw note worked out with the forecast route's `derivedSnowColumns` from the same answer. `GET /areas/{id}/glance` passes the area's other elevations and answers `elevations`: `{label, feet, default, next24h, next3d, next7d}` per elevation, the place's own first, empty when the weather has no numbers. The digest asks for an area's default elevation when it isn't the place's own.
- **Web, area rules** (`apps/web/app/areas/elevations.ts`): the `ElevationsSource` port (`PUT /areas/{id}/elevations`), the address parameter, which elevation the page shows (`chosenElevation`), the switch's segments, the editor's checks and messages.
- **Web, forecast page**: `app/forecast/load.ts` (`chosenElevationFor`, and `loadForecast` and `loadProbabilities` with the elevation, shared by the page and its title), `app/forecast/elevation-switch.tsx` (the switch and the note), `app/areas/elevations-editor.tsx` (the editor), `app/areas/actions.ts` (`setElevationsAction`).
- **Web, Areas table**: `app/areas/compare.ts` (`areaFacts`, `subRows`, `weekScale`, the open areas), `app/areas/areas-table.tsx` (`ElevationRow`).
- **Adapter**: `lib/medi-api-client.ts` sends `elevationFeet`, reads `derived`, `derivedFromElevation` and `notes` on the forecast, `elevations` on areas and the glance, and calls `PUT /areas/{id}/elevations`.
- **Tests**: `internal/weather/today_test.go`, `cmd/api/areaglance_test.go`, `app/areas/elevations.test.ts`, `app/areas/compare.test.ts`, `app/areas/areas-table.test.tsx`, `app/areas-table/page.test.tsx`, `app/forecast/elevation-switch.test.tsx`, `app/forecast/page.test.tsx`, `lib/areas-client.test.ts`, `lib/glance-client.test.ts`, `lib/weather-forecast-client.test.ts`.
