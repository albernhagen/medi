# Snow on days 8 to 14

The forecast page shows each model's snow for all 14 days, as far as that model runs (MEDI-619). Before this, model snow stopped at day 7 and days 8 to 14 showed only the ensembles' chances (MEDI-342), because the models' average matches measured snow less well by then: its correlation with SNOTEL water falls from 0.92 at day 0 to 0.56 at day 7. Andy asked why the 14-day forecast stops showing snow at 7 days, and decided on 2026-12-30: "Not worried about 7+ days being uncertain, i think that's understood." So nothing on the page marks the later days as less certain.

One in, one out: this adds no screen, setting, store or endpoint. The models' snow on day cards 8 to 14 replaces the ensembles' range and "chance of 1″ or more" line.

## Product

- **14-day strip:** all 14 cards match: the models' lowest to highest snow, its bar, the snow type word and "N of M models". A day no model fully covers has no card. See [14 days, day by day](day-strip.md).
- **Snow total chart:** each model's line runs to its last hour. A model that stops before the range ends has its "<name> ends" label there, and a dash in the readings after it.
- **Snowfall per 6 hours:** a bar for every block at least one model in consensus reaches.
- **Chances:** the likely range and the "Chance of snow by day" rows cover all 14 days, as before ([probability view](probability-view.md)).
- **Storm headline:** a storm, smaller snowfall or next storm with any hour past day 7 is written low to high, never "about 5″". Day 1 is today's local date at the point; day 7 ends at local midnight after the 7th date.
- **Daily email:** it shows 3 days of weather lines, never a day past day 7, and makes no ensemble calls. Its overview table has the models' average 14-day snow (MEDI-767), the only number that goes past day 7. `MaxEmailDays` in `apps/api/internal/digest/template.go` names the limit for days, and the weather lines go through `emailDays`, which holds any per-day list to it; a test feeds 14 days and checks that none past day 7 shows and the 14-day total does.

## Architecture

- `apps/web/app/forecast/long-range.ts` (no React, no clock): `isPastSkill` (day 8 or later) and `spanRange` (a range that never collapses to one number). Only `storm.ts` uses them, in `rangeWords(storm, pastWeek)`.
- The strip and the charts have no day 7 rule: `toDayCards` in `day-strip.ts`, `snowBlocks` in `hourly-charts.ts` and `readingsAt` in `stake.ts` treat every day alike. Only the snow field gets the probabilities; the strip doesn't.
- The probabilities API still sends each day's snowfall range (`daily[].snowfall`). The web client checks it, but no screen shows it.
- Tests: `long-range.test.ts` (day counting, ranges), `long-range-page.test.tsx` (the strip and the charts at 14 days), `day-strip.test.ts`, `storm.test.ts`, and `template_test.go` for the email.
