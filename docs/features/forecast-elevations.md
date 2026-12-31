# Forecast elevations

A saved area that follows more than one elevation gets a switch under its name on the forecast page, and the Areas table shows its snow as a range across them (MEDI-350). Andy, 2026-12-29: "i'm curious at the pass but i'm also curious 1500ft up to where I'd skin to go ski." The API side is [area-elevations.md](area-elevations.md) (MEDI-348, [ADR-0161](../architecture/adr/0161-derived-elevation-forecast.md)). Security notes: [forecast-elevations.md](../security/forecast-elevations.md).

One in, one out: adds a switch and an editor to the forecast header, an `elevations` field to the glance answer and a detail line to the Areas table. Nothing goes: the elevations were already held by the API with no way to see or change them in the web.

## Product

### The switch

- Under a saved area's name, one segment per elevation: its label over its feet ("Pass" over "11,018 ft", "Ski line" over "12,500 ft"). The place's own elevation is first and shown by default.
- Each segment is a link. The choice is in the address, `&elevation=12500`, so it can be shared and bookmarked. The place's own has no `elevation` in the address.
- An area with one elevation shows no switch. A point that isn't a saved area shows nothing.
- The page uses the address's elevation only when the shown area follows it. Any other value (a number the area doesn't follow, text, a number out of range) shows the place's own, and the API is never asked for it.
- At 360 px the segments share the row's width and wrap their text, so the switch never scrolls sideways.

### What the choice changes

- Reloads, for that elevation: the "Right now" line, the storm headline, the 14-day strip, the hour by hour charts and their chances, and the snow by model table. The API works them out from the forecast at the place's own elevation; Medi makes no Open-Meteo call for the other elevation.
- Leaves as they are: the avalanche danger, the forecasters' words, the stations and their distance and height against the place's own elevation, and the AI summary.
- The danger drawing marks the band the chosen elevation sits in only when the center gives band elevations. No center Medi reads gives them today, so it marks nothing.
- While a derived elevation is shown, a quiet line under the switch gives the API's note: "Worked out from the forecast at 11,018 ft. Temperature and the rain or snow line follow the height. Water and wind are the same at every elevation, because the models can't tell them apart." When the API sends no note, Medi writes the same sentence without the last clause.

### Edit elevations

- "Edit elevations" sits beside the switch, and shows for an area with one elevation too, so more can be added. It opens in place: up to three rows of a label and feet. The first row is the place's own: its label can change, its feet can't. "Add an elevation" suggests 1,500 ft above the place. Remove takes a row out. Escape or Cancel closes it without saving.
- Medi checks the rows as the API would (at most 3; labels up to 60 characters; feet 0 to 20,500 and within 6,000 ft of the place's own) and says what to fix. The API checks again. On save the page comes back with the new switch, and the Areas page is read again.
- The [add-place sheet](add-a-place.md) offers only the place's own elevation and 1,500 ft above it. Labels, other heights and a third elevation are set here.

### Areas table

- For an area with more than one elevation, the Next 24 h, 3 days and 7 days columns show the lowest to the highest across its elevations ("4.0–7.0″"), and sort and draw the 7-day bar by that range.
- Under the area's name, "Snow at 2 elevations" opens a list with each elevation's own numbers: "Ski line, 12,500 ft: next 24 h 1.5–3.0″, 3 days 3.0–5.0″, 7 days 5.0–7.0″".
- It costs no Open-Meteo call: the glance works the other elevations out from the same stored forecast it already reads, in the same request.
- The daily email is unchanged.

## Architecture

- **API** (`apps/api`): `weather.TodayService.GetToday` takes the other elevations and returns `Today.AtElevations`, their snow ranges worked out with the forecast route's `derivedSnowColumns` from the same answer. `GET /areas/{id}/glance` passes the area's other elevations and answers `elevations`: `{label, feet, next24h, next3d, next7d}` per elevation, the place's own first, empty when the weather has no numbers. The digest keeps calling it with none.
- **Web, area rules** (`apps/web/app/areas/elevations.ts`): the `ElevationsSource` port (`PUT /areas/{id}/elevations`), the address parameter, which elevation the page shows (`chosenElevation`), the switch's segments, the editor's checks and messages.
- **Web, forecast page**: `app/forecast/load.ts` (`chosenElevationFor`, and `loadForecast` and `loadProbabilities` with the elevation, shared by the page, its title and the area header), `app/forecast/elevation-switch.tsx` (the switch and the note), `app/areas/elevations-editor.tsx` (the editor), `app/areas/actions.ts` (`setElevationsAction`).
- **Web, Areas table**: `app/areas/compare.ts` (`windowOf` takes the range across elevations, `elevationLines`), `app/areas/areas-table.tsx`.
- **Adapter**: `lib/medi-api-client.ts` sends `elevationFeet`, reads `derived`, `derivedFromElevation` and `notes` on the forecast, `elevations` on areas and the glance, and calls `PUT /areas/{id}/elevations`.
- **Tests**: `internal/weather/today_test.go`, `cmd/api/areaglance_test.go`, `app/areas/elevations.test.ts`, `app/areas/compare.test.ts`, `app/forecast/elevation-switch.test.tsx`, `app/forecast/page.test.tsx`, `lib/areas-client.test.ts`, `lib/glance-client.test.ts`, `lib/weather-forecast-client.test.ts`.
