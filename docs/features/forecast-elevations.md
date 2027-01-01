# Forecast elevations

A saved area that follows two or three elevations shows them side by side on its forecast page, with one switch that moves every chart, and has rows of its own in the Areas table (MEDI-350, MEDI-637, MEDI-653). Andy, 2026-12-29: "i'm curious at the pass but i'm also curious 1500ft up to where I'd skin to go ski." Andy, 2026-12-30: "I'd really want to see some of the data almost side by side." The API side is [area-elevations.md](area-elevations.md) (MEDI-348, [ADR-0161](../architecture/adr/0161-derived-elevation-forecast.md)). Security notes: [forecast-elevations.md](../security/forecast-elevations.md).

One in, one out: "By elevation" and its switch (MEDI-653) replace the header's switch of links from MEDI-350. MEDI-637's rows in the Areas table replace the "Snow at 2 elevations" list and the range across elevations.

## Product

### By elevation

- The first section of the area page's [Charts view](area-views.md), only for a saved area with two or three elevations. Overview's link to Charts opens at it.
- On a wide screen each elevation is a row, highest first. At 700 px and narrower each is a column and the measures are the rows. Nothing scrolls sideways at 360 px.
- An elevation shows its feet in bold ("11,018 ft"), then its name in quiet text. The API's own label "Place", and a label that only repeats the feet, aren't shown.
- The measures, each from the forecast at that elevation:

| Measure                                   | What it is                                                                                                                                                                                                                                                                       |
| ----------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Snow, next 24 h (largest), 3 days, 7 days | The models' average from the current hour, by the Areas table's rule: a model with a gap in the window is left out                                                                                                                                                               |
| Snow type, 7 days                         | The [snow type word](forecast-water-and-snow-math.md) and its ratio, "Light, 17 to 1", or "Too little snow"                                                                                                                                                                      |
| Low / high today                          | The same as today's card in the 14 days                                                                                                                                                                                                                                          |
| Wind today                                | The average wind from 6 AM to 6 PM, the peak gust and its hour. One cell across every elevation, "same at all elevations": the models give one wind for the place                                                                                                                |
| Freezing level                            | The next 7 days in words, from the models' middle freezing level against the elevation: "Above freezing Thu afternoon" for the first time it is above, else "Near freezing Fri morning" when it comes within 1,000 ft, else "Below freezing all week". Today is "this afternoon" |

- **Default:** the default elevation says "★ Default". The others have "Make default". Once saved, the mark moves and a status line says so; the charts stay on the elevation shown. When it isn't saved, the old default stays marked and the line says the change wasn't confirmed. A line under the table says what the default is for: the Areas table and the daily email.
- **When a forecast doesn't load:** its cells are dashes, with one sentence naming the elevation. When the [request limit](rate-limit.md) held it back, the line says so and when to try again. The others still show. When it is the one the page shows, the page has no charts: the table stands under the message, so another elevation can be chosen.

### The switch

- One button per elevation, highest first, "Charts at 12,518 ft, 11,018 ft". In Charts it is in the strip that stays pinned over the charts. In every other view it is in the header, as "Forecast at".
- Pressing a button there, or an elevation's button or cells in the table, moves every chart, "Right now" and the day cards. The snow stake, the days shown and the other choices on the charts stay.
- The choice is in the address, `&elevation=12500`, so a link opens the same view. It replaces the address, so Back leaves the page.
- An address with no `elevation` opens the area's default. So does one that names an elevation the area doesn't follow, text, or a number out of range: the API is never asked for it.
- "Make default" puts the elevation on screen in the address, so the page doesn't move. Nobody chose that elevation, so the Forecast tab still opens the area's default. Choosing one with the switch or the table, or reloading the page, makes it the one the Forecast tab opens.
- An area with one elevation, and a point that isn't a saved area, show no switch and no table.

### What the choice changes

- Moves to that elevation: the "Right now" line, the storm headline, the 14-day strip, the hour by hour charts and their chances, and the snow by model table. The API works them out from the forecast at the place's own elevation; Medi makes no Open-Meteo call for the other elevation. A higher elevation never shows less snow than a lower one (MEDI-815).
- Stays as it is: the avalanche danger, the forecasters' words, the stations and their distance and height against the place's own elevation, and the AI summary.
- The snow total chart also has a thin grey line for each other elevation's average, with its feet on the line, and this elevation's average in bold dots. Both follow the models that are on. The column beside the chart gives each average in words.
- The danger drawing marks the band the chosen elevation sits in only when the center gives band elevations. No center Medi reads gives them today, so it marks nothing.
- While an elevation other than the place's own is shown, a quiet line under the header's switch gives the API's note: "Worked out from the forecast at 11,018 ft. Temperature and the rain or snow line follow the height. Water and wind are the same at every elevation, because the models can't tell them apart." When the API sends no note, Medi writes the same sentence without the last clause. In Charts the note is in the table's "How to read this".

### Edit elevations

- "Edit elevations" is inside the header's Manage (MEDI-706), and shows for an area with one elevation too, so more can be added. It opens in place: up to three rows of a label and feet. The first row is the place's own: its label can change, its feet can't. "Add an elevation" suggests 1,500 ft above the place. Remove takes a row out. Escape or Cancel closes it without saving.
- Medi checks the rows as the API would (at most 3; labels up to 60 characters; feet 0 to 20,500 and within 6,000 ft of the place's own) and says what to fix. The API checks again. On save the page comes back with the new switch, and the Areas page is read again.
- For an account that reads Medi in [metric](unit-choice.md), the editor takes metres (MEDI-899). Medi still stores feet.
  - A height nobody changed goes back as the feet it was, so rounding never moves a stored elevation. A changed one is saved as the nearest foot.
  - The range is the same. The limits it names are rounded down, 0 to 6,248 m and within 1,828 m of the place's own, so every height it allows in words is allowed.
  - The API's automatic label in feet, "12,518 ft", shows as an empty label.
  - The rest of the forecast page is still in feet, except the place card on the map of nearby places, which opens the add-place sheet.
- The [add-place sheet](add-a-place.md) offers only the place's own elevation and 1,500 ft above it. Labels, other heights and a third elevation are set here.

### Areas table

- Every area's name has its default elevation under it ([areas-dashboard.md](areas-dashboard.md)): the place's own unless the user picked another (MEDI-652, [area-elevations.md](area-elevations.md)). The area's row, its map pin, the lead sentence and sorting all use that elevation only.
- An area with more has a button in its Area cell, "1 more elevation" or "2 more elevations" (`aria-expanded`). It opens one table row per other elevation, the place's own too when it isn't the default, right under the area's: the elevation indented, "Ski line, 12,500 ft", then its own average, likely range, 7-day bar and 14-day snow with its count of models (MEDI-766) under the table's columns, in whichever column group shows.
- The API's automatic label "Place", and a label that only repeats the feet, don't show as names.
- Danger, the last 24 h, snowpack, wind and the freezing level don't vary by elevation, so those cells say "same" in quiet text. A window with no value shows a dash, and so do the three days' weather: the API works out temperature and sky at the default elevation only (MEDI-641). These rows have no danger band and no "Good snow" tag. A screen reader hears the area's name before the elevation.
- Sorting moves an area with its open rows. Which areas are open is kept in the tab's session storage (`medi.areasOpen`), or until the page closes when storage is blocked.
- No button and no rows show while the glance loads, after it fails, or when its weather has no numbers.
- On `/areas-table`, the page for browsers without JavaScript, every row is open and there is no button.
- It costs no Open-Meteo call: the glance works the other elevations out from the same stored forecast it already reads, in the same request.
- The daily email uses the default elevation too ([daily-digest.md](daily-digest.md)).

## Architecture

- **API** (`apps/api`): `weather.TodayService.GetToday` takes the other elevations and returns `Today.AtElevations`, their snow, good-snow numbers and thaw note worked out with the forecast route's `derivedSnowColumns` from the same answer. `GET /areas/{id}/glance` passes the area's other elevations and answers `elevations`: `{label, feet, default, next24h, next3d, next7d, next14d}` per elevation, the place's own first, empty when the weather has no numbers. The digest asks for an area's default elevation when it isn't the place's own.
- **Web, area rules** (`apps/web/app/areas/elevations.ts`): the `ElevationsSource` port (`PUT /areas/{id}/elevations`, and `PATCH /areas/{id}` with `defaultElevationFeet`), the address parameter, which elevation the page shows (`chosenElevation`), what the table and switch offer (`elevationOptions`), saving a default (`saveDefault`), the editor's checks and messages.
- **Web, forecast page** (`apps/web/app/forecast`):
  - `page.tsx` reads the saved areas before the forecast, because only they say what the default is.
  - `load.ts`: `loadElevationForecasts` asks for the other elevations once the shown one is in, only in Charts or when the shown one failed. They stream in.
  - `by-elevation.ts` works out the table's numbers and words. `by-elevation-slot.tsx` streams them into `by-elevation-view.tsx`: one table, which `by-elevation.css` lays out as rows or columns.
  - `elevation-choice.tsx` holds the elevation shown and "Make default", for the table and `elevation-switch.tsx`.
  - `elevation-lines.ts` has the other elevations' lines on the snow total chart. `streamed-panel.ts` keeps the likely range and lines of one elevation off another's charts.
- **Web, editor**: `app/areas/elevations-editor.tsx`, and `app/areas/actions.ts` (`setElevationsAction`, `setDefaultElevationAction`).
- **Web, Areas table**: `app/areas/compare.ts` (`areaFacts`, `subRows`, `weekScale`, the open areas), `app/areas/areas-table.tsx` (`ElevationRow`).
- **Adapter**: `lib/medi-api-client.ts` sends `elevationFeet`, reads `derived`, `derivedFromElevation` and `notes` on the forecast, `elevations` on areas and the glance, and calls `PUT /areas/{id}/elevations` and `PATCH /areas/{id}`.
- **Tests**: `internal/weather/today_test.go`, `cmd/api/areaglance_test.go`, `app/areas/elevations.test.ts`, `app/areas/elevations-editor.test.tsx`, `app/areas/compare.test.ts`, `app/areas/areas-table.test.tsx`, `app/areas-table/page.test.tsx`, `app/forecast/by-elevation.test.ts`, `app/forecast/elevation-lines.test.tsx`, `app/forecast/elevation-switch.test.tsx`, `app/forecast/page.test.tsx`, `lib/areas-client.test.ts`, `lib/glance-client.test.ts`, `lib/weather-forecast-client.test.ts`, and `e2e/by-elevation.spec.ts` in a real browser.
