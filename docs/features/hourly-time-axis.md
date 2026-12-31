# A date and time axis that stays in view on the hourly charts

On the forecast page's hourly charts, the reader can always see which day, date and hour they are looking at (MEDI-282). Before this, five stacked charts shared one row of day names at the very bottom, with no dates, and on a phone that row sat about 1,300 px below the first chart. The stake row gains a band of dates and starts to stick; the band replaced that row (MEDI-619).

## Product

- **The stake reading** shows weekday, date and hour: "Wed Dec 30, 11 PM". The stake card beside each chart, above 700 px, uses the same words. Screen readers hear the slider in whole words: "Wednesday, December 30, 11 PM".
- **The day band** sits under the stake slider: one cell per day with its weekday and date, "Wed Dec 30". Each cell is as wide as that day's hours on the charts' time scale, so its left edge lines up with the midnight line in every chart. On a narrow phone cell the date wraps under the weekday.
- **It stays in view.** The stake reading, the slider and the day band are one row that sticks to the top of the screen while the charts scroll under it, with the model key under it (MEDI-422, `model-key.md`), and lets go after the last chart. On a phone the bottom navigation stays where it is, below. The 14-day strip above the forecasters' words replaced the old "Snow by day" row (MEDI-298, `day-strip.md`); pressing a day card scrolls this row into view.
- **Midnight and now.** Every hourly chart draws a line at each midnight and a dotted white line at the current hour. The current hour comes from the reader's clock once the page loads, and moves on each minute; when the clock is outside the forecast, such as on the sample, there is no dotted line.
- **The pinned row keeps one height (MEDI-423).** The stake reading is one line at 17 px bold with tabular numbers on every screen, so it never wraps as the stake moves and the page under it doesn't jump. From 701 to 1000 px, where the reading column is 176 px, it drops the weekday ("Dec 30, 11 PM"); the day band still names the day. If a label is still too long, its end is cut with an ellipsis. The readings beside the charts keep their height too (MEDI-620, `forecast-charts.md`). The header's "Forecast as of" time is not pinned, but it also stays on one line with tabular numbers.
- The stake still moves with the slider, by dragging or hovering on the charts and with the arrow keys.
- **No day names under the last chart.** MEDI-619 removed that row, because the day band shows the days, with dates, at every chart.
- Not in this change: night shading, and choosing 3, 7 or 14 days.

## Architecture

- `apps/web/app/forecast/stake.ts` (no React) holds the rules, unit tested in `stake.test.ts`: `hourLabel` and `hourWords` (the stake's words), `hourLabelParts` (the weekday apart from the date and hour, so the pinned row can drop it), `dayDate` (a cell's words), `dayCells` (one cell per local date, with its first hour and hour count), `midnightHours` (the hours that start at local midnight) and `nowHour` (the hour a clock falls in, read from each time's own offset).
- `apps/web/app/forecast/charts.tsx` draws them: `DayBand` under the slider, and `Midnights` and `NowLine` inside every chart's grid. `SnowField` reads the clock in an effect, so the server's render and the browser's first render match; the optional `startNow` prop sets the first render's clock for tests.
- `apps/web/app/globals.css`: `.field-hours` wraps the stake row and the charts, `.field-sticky` holds the stake row and the model key and is `position: sticky; top: 0` on the field colour, `.day-band` lays out the cells, and `.plot .now-line` is the dotted line.
- Tests: `stake.test.ts` (labels, cells, midnights, the current hour across offsets), `page.test.tsx` (every chart has the midnight lines and the current-hour line, the band's five cells at 20% each, the sticky rule) and `hour-by-hour-page.test.tsx` (nothing after the last chart, and the sticky block's parent ends there).
