# Days 8 to 14 as chances and ranges

Past day 7 the forecast page shows the ensembles' chance of 1″ or more and the range 8 in 10 of their runs fall in, never a single snow total (MEDI-342). Forecast skill drops after a week: the correlation of the model average with SNOTEL water falls from 0.92 at day 0 to 0.56 at day 7. Andy asked on 2026-12-30 for the hourly charts to show 14 days, so the charts reach day 14 and only the form of the snow totals changes past day 7.

One in, one out: this adds no screen, setting, store or endpoint. It replaces the model snow totals on days 8 to 14 with the ensemble chances the page already loads.

## Product

- **Day 1** is today's local date at the point. Day 7 ends at local midnight after the 7th date. Days 1 to 7 keep their single snow totals everywhere.
- **14-day strip:** each card for days 8 to 14 shows the 10th to 90th percentile of the ensembles' day totals ("0.4–6″"), its bar on the 0 to 10″ scale, and "42% chance of 1″ or more". The range never shrinks to one number: equal ends read "3.0–3.0″". Under 0.3″ at the 90th percentile it says "No snow". The numbers come from all the ensembles together, whatever the charts' ensemble choice is. Sky, high and low, gust and the model count stay as on other days. A day past day 7 gets a card even when no model covers it.
- While the ensembles load, those cards say "Loading chance". When the ensembles failed, or have no full day for that date, they say "Chance unavailable". They never fall back to a model total.
- **One line** under the strip's note says skill is low past a week, whenever a card past day 7 shows.
- **Snow total chart:** at the 14-day range, each model's line ends at the end of day 7, with one label there, "Chances only past day 7", in place of an "ends" label per model. The chance bands go on to day 14. With the stake past day 7, the reading beside the chart, the stake card and the closed group's header give the bands' likely range ("Likely 3.1–7.0″") and no model totals: beside the chart each model keeps its row with a dash, so the page holds still (MEDI-620). When the bands are off or not there, the reading says so in one sentence. The model key's chips read "ended" past day 7.
- **Other charts** (snow depth, temperature, water, wind and gusts) keep each model's line for as long as that model has data.
- **Storm headline:** a storm, smaller snowfall or next storm with any hour past day 7 is written low to high, never "about 5″".
- **Daily email:** unchanged. It never shows a day or total past day 7 (3 days of weather lines and a 7-day column) and makes no ensemble calls. `MaxEmailDays` in `apps/api/internal/digest/template.go` names the limit, and the weather lines go through `emailDays`, which holds any per-day list to it; a test feeds 14 days and checks none past day 7 shows.

## Architecture

- `apps/web/app/forecast/long-range.ts` (no React, no clock): `SKILL_DAYS`, `SKILL_NOTE`, `isPastSkill` and `skillHours` (the hours inside days 1 to 7), `endSnowTotals` (blanks every snow total from day 8, leaving the other series whole), `spanRange` and `lateSnowWords` (ranges that never collapse).
- `apps/web/app/forecast/probabilities.ts`: each `ChanceDay` now carries `snowfall`, the 10th and 90th percentile from the API's `daily[].snowfall`.
- `apps/web/app/forecast/day-strip.ts`: `toDayCards(forecast, today)` marks cards past day 7 `longRange`, with no model snow; `longRangeSnow` turns the ensembles' day into the card's range, bar and chance, or "unavailable".
- `apps/web/app/forecast/day-strip-view.tsx`: draws those cards from the same probabilities promise as the snow field, and the skill line.
- `apps/web/app/forecast/forecast-screen.tsx`: builds the probability panel once and passes it to both the strip and the field.
- `apps/web/app/forecast/view.ts`: `today` from the point's zone, and `skillHours` for the field.
- `apps/web/app/forecast/charts.tsx`: `SnowField` takes `skillHours`, ends the snow totals there and writes the late readings; `SnowChart` draws the day 7 label.
- `apps/web/app/forecast/storm.ts`: `rangeWords(storm, pastWeek)`.
- No API change: the probabilities API already sends 14 days of per-day ranges.
- Tests: `long-range.test.ts` (day counting, the cut, ranges, cards), `long-range-page.test.tsx` (the strip and the charts at 14 days), `storm.test.ts`, `probabilities.test.ts`, and `template_test.go` for the email.
