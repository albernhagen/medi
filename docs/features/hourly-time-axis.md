# A date and time axis that stays in view on the hourly charts

On the forecast page's hourly charts, the reader can always see which day, date and hour they are looking at (MEDI-282). Before this, five stacked charts shared one row of day names at the very bottom, with no dates, and on a phone that row sat about 1,300 px below the first chart. The stake row gains a band of dates and starts to stick; the band replaced that row (MEDI-619).

## Product

- **The stake reading** shows weekday, date and hour: "Wed Dec 30, 11 PM". The stake card beside each chart, above 700 px, uses the same words. Screen readers hear the slider in whole words: "Wednesday, December 30, 11 PM".
- **The day band** sits under the stake slider: one cell per day with its weekday and date, "Wed Dec 30". Each cell is as wide as that day's hours on the charts' time scale, so its left edge lines up with the midnight line in every chart. On a narrow phone cell the date wraps under the weekday.
- **It stays in view.** The stake reading, the slider and the day band are one row that sticks to the top of the screen while the charts scroll under it, with the model key under it (MEDI-422, `model-key.md`), and lets go after the last chart. On a phone the bottom navigation stays where it is, below. The 14-day strip above the forecasters' words replaced the old "Snow by day" row (MEDI-298, `day-strip.md`); pressing a day card scrolls this row into view.
- **Midnight and now.** Every hourly chart draws a line at each midnight and a dotted white line at the current hour. The current hour comes from the reader's clock once the page loads, and moves on each minute; when the clock is outside the forecast, such as on the sample, there is no dotted line.
- **The pinned row keeps one height (MEDI-423).** The stake reading is one line at 17 px bold with tabular numbers on every screen, so it never wraps as the stake moves and the page under it doesn't jump. From 701 to 1000 px, where the reading column is 176 px, it drops the weekday ("Dec 30, 11 PM"); the day band still names the day. If a label is still too long, its end is cut with an ellipsis. The readings beside the charts keep their height too (MEDI-620, `forecast-charts.md`). The header's "Forecast as of" time is not pinned, but it also stays on one line with tabular numbers.
- The stake still moves with the slider, by hovering or dragging on the charts (on a phone with days off screen a drag scrolls them instead) and with the arrow keys. A click or a tap pins its time ([pin a time](pin-chart-time.md), MEDI-622). "Pinned" and Release have a line of their own under the date and time, always kept, so the row is about 30 px taller than before there; on a phone they share the date's line, which is always 44 px tall.
- **No day names under the last chart.** MEDI-619 removed that row, because the day band shows the days, with dates, at every chart.
- Not in this change: night shading, and choosing 3, 7 or 14 days.

### Swiping through the days on a phone (MEDI-916)

Before, a phone fitted the chosen days into about 330 px: 3 days could be read but ended there, and 14 were too tight. At 700 px and narrower, 3, 7 or 14 days is now how many fit on the screen, and a sideways swipe on any hourly chart reaches the rest.

- **Everything moves together:** the day band, the weather and light row, the chance cells and every open chart. Headers, readings, the model key and the page stay put. A swipe on the day band or the chance cells works too. At 14 days everything fits and nothing scrolls.
- **The gesture:** the charts follow the finger and glide on after it, to a whole hour. A finger on a gliding chart stops it and pins nothing. An up or down swipe scrolls the page. A mouse in a narrow window has no swipe; its slider and arrow keys reach every hour.
- **The slider** covers the hours on screen. An arrow key, Page Up, Page Down, Home or End goes past them, and the charts follow with a day to spare. A finger that leaves the thumb at the last or first hour shown brings in the next day when it lifts.
- **The chosen time** and its readings don't change while the charts scroll. Off the screen, the time is still named above the slider, a pin stays, and the thumb waits at the nearest hour shown.
- **The edges:** a 32 px fade where there are more days. Scale labels and line names stay at the screen's edge, the names level with their lines.
- **The vertical scale** of each chart fits the days on screen. It changes once, when the scroll stops, and no row changes height.
- **A day pressed on Overview** opens in the middle of the screen, or as near as the first and last day allow. The days choice stays as it was. Above 700 px such a day still widens the range.
- **Turning the phone** past 700 px: if the chosen time is on a day past the range, the range widens to 7 or 14 days to hold it, and a pin stays. The wider range isn't saved, and turning back restores the phone's days choice.
- Another choice of days keeps the chosen time on the screen if it was there.

One in, one out: this adds no screen, setting or endpoint. On phones it replaces the axis that ended with the chosen days.

## Architecture

- `apps/web/app/forecast/stake.ts` (no React) holds the rules, unit tested in `stake.test.ts`: `hourLabel` and `hourWords` (the stake's words), `hourLabelParts` (the weekday apart from the date and hour, so the pinned row can drop it), `dayDate` (a cell's words), `dayCells` (one cell per local date, with its first hour and hour count), `midnightHours` (the hours that start at local midnight) and `nowHour` (the hour a clock falls in, read from each time's own offset).
- `apps/web/app/forecast/charts.tsx` draws them: `DayBand` under the slider, and `Midnights` and `NowLine` inside every chart's grid. `SnowField` reads the clock in an effect, so the server's render and the browser's first render match; the optional `startNow` prop sets the first render's clock for tests.
- `apps/web/app/globals.css`: `.field-hours` wraps the stake row and the charts, `.field-sticky` holds the stake row and the model key and is `position: sticky; top: 0` on the field colour, `.day-band` lays out the cells, and `.plot .now-line` is the dotted line.
- **Swiping:** `chart-scroll.ts` (no React) holds the rules: the hours on screen, where a glide rests, what brings an hour into view, the slider's keys. `chart-scroller.tsx` moves the charts. Each drawing is as wide as all 14 days and sits in a track (`.chart-track`) inside a window that cuts it off (`.chart-window`). A swipe sets the same transform on every track in one frame, with no React render; `SnowField` draws the charts once more when they rest, with the new scales. Only the line names and the slider follow on the way, through `useLiveFirst`. There is no native scroller: one around the charts would stop the stake row sticking, and one in each would drift apart while gliding.
- The edge labels are a second drawing, `.chart-edges`, over the track. With every hour on screen, as above 700 px, each chart is still one drawing with no window.
- A phone's page now holds all 14 days of every chart, as it did before only with 14 days chosen. So does the first page the server sends, which is always the phone's.
- Tests for swiping: `chart-scroll.test.ts` (the rules), `chart-scroll-page.test.tsx` (the charts on a stand-in for the browser) and `chart-scroll.spec.ts` in the [browser tests](browser-tests.md).
- Tests: `stake.test.ts` (labels, cells, midnights, the current hour across offsets), `page.test.tsx` (every chart has the midnight lines and the current-hour line, the band's five cells at 20% each, the sticky rule) and `hour-by-hour-page.test.tsx` (nothing after the last chart, and the sticky block's parent ends there).
