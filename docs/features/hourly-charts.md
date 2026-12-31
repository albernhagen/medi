# Hour by hour: 3, 7 or 14 days, night, and charts that open and close

The forecast page's hourly charts can show 3, 7 or all 14 days, shade the nights, and fold each chart away (MEDI-301). Before this the charts stopped at 5 days while the data ran two weeks. Plan: `docs/product/redesign.md`, "Hour by hour", items 1, 4 and 6.

One in, one out: the range choice is a new setting kept on the device. It replaces the fixed 5-day axis. The open and closed charts are a second kept setting with nothing to replace: before this, charts could not close at all.

## Product

- **The heading** is "Hour by hour". Beside it, a choice of 3 days, 7 days or 14 days. With no saved choice it is 7 days above 700 px and 3 days at 700 px and narrower. The field's media query is built from `PHONE_MAX_WIDTH` in `hour-by-hour.ts`, the same 700 px the stylesheet uses. The choice is kept on the device (localStorage) and shows again after a reload.
- **Every chart follows the range:** the time scale, the day band under the slider, the slider itself, the chance rows and every chart. If the stake's hour is past the end of a newly chosen range, the stake moves to the range's last hour. With fewer days of data than the range, the charts show every day there is.
- **The stake's first hour** is the last hour of the snowiest of the first 3 days, so it is inside whichever range is chosen. Before, it was the snowiest of the 5 days shown.
- **At 14 days** the day band writes "Tu 29": two letters and the date, so each cell fits about 23 px at 360 px. Cells keep their share of the width and clip, so the band never scrolls sideways. The chance of snow cells are as narrow, so they drop the percent sign ("100", "<1") and their padding, and the row's note adds "The numbers are percent." A screen reader still hears "100%".
- **A model that ends inside the range** stops its line at its last hour, with "<name> ends" on the snow total chart. Missing hours are gaps, never 0.
- **Past day 7** (MEDI-342) the snow total chart shows only the chance bands: every model's snow total line ends at the end of day 7 under one "Chances only past day 7" label. The other charts keep each model's line as far as its data runs. See [days 8 to 14](long-range-chances.md).
- **Night:** every chart has a darker column from each sunset to the next sunrise, and before the first sunrise, behind the data. The times are the API's sunrise and sunset for each date (MEDI-275). A date without them gets no column rather than a guessed one. The colour is `--field-night` in `design.md`.
- **A note under the model key:** "Past about day 5 the models step every 3 to 6 hours, so later days read as blocks, not exact hours."
- **Chart groups:** Snow total, Snowfall per 6 hours, Temperature, Freezing level, Wind gusts, Sky and Snow depth (MEDI-303, see `forecast-charts.md`) each have a header button (`aria-expanded`) with the chart's name, its reading at the stake and a short note. Pressing it closes the chart; closed, only the header shows, so the reading stays in view, and pressing it again opens it. Snow depth is closed at first, the rest open, Sky included (MEDI-621). Which are closed, and which of the closed-at-first ones the reader opened, are kept on the device. A saved list that has Sky closed keeps it closed. Before MEDI-621, pressing any chart's header saved Sky as closed unless the reader had opened it, so those readers still see it closed until they open it.

## Architecture

- `apps/web/app/forecast/hour-by-hour.ts` (no React) holds the rules, unit tested in `hour-by-hour.test.ts`: the ranges and their default by width, reading and writing the range and the closed groups (keys `medi.hourlyDays` and `medi.closedCharts`), the hours a range covers, keeping the stake inside it, the night spans from sunrise and sunset (read from each time's own offset, so a daylight saving change is placed right), the day band's short words and each group header's reading.
- `apps/web/app/forecast/view.ts` sends 14 days of hours (`FIELD_DAYS`) and `nights`, the night spans in hours from the first hour.
- `apps/web/app/forecast/charts.tsx`: `SnowField` keeps the range and the closed groups in state, read from the device after the first render so the server's and the browser's first render match, and cuts the hours and the ensemble bands to the range with `firstHours`. It draws the heading and `RangeChoice`; `Svg` draws the night columns first in every chart; `GroupRow` is a chart with its header button. The test-only props `startDays` and `startClosed` set the first render.
- `apps/web/app/forecast/forecast-screen.tsx` no longer writes the heading; it passes `nights` and the stake's first hour.
- `apps/web/app/globals.css`: the `--field-night` token, `.field-head`, `.range-choice`, `.day-band.short`, `.group-toggle` and `.plot .night`.
- Tests: `hour-by-hour.test.ts` (the rules) and `hour-by-hour-page.test.tsx` (a 14-day forecast with one model ending after day 10: each range's slider, band and midnight lines, the width defaults, the short labels, the stake moved into range, the line that stops, night columns on every chart, open and closed groups).
