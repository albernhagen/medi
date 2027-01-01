# Terrain-adjusted total

The forecast page shows a second snow and water total beside the raw one, corrected by what a nearby snow station measured (MEDI-358). The raw total stays the main figure. Until the API stores station factors every answer has none, so the page says no adjustment is available.

One in, one out: this adds no screen, link, setting, store or endpoint. Nothing goes, because the adjusted total only means something next to the raw one.

## Product

- **Where:** under the snow by model table, above "How snow is worked out". It covers the table's days: the next 7, on phones too, where the table itself shows 5.
- **Raw total:** the table's Average row, added up before rounding: snow to one decimal, and under it "Water (rain and melted snow)" to two. If no model has a full day of data on one of the days, the total stops at the day before and says how many days it covers. If that is the first day, there is no total.
- **Adjusted for terrain:** the same days and models, with each model's water times its factor. It names the factor and the station: "× 0.82, from Red Mountain Pass", or "× 0.82 to 1.10 by model, from Red Mountain Pass" when the models' factors differ.
- **A model with no factor** counts with its raw numbers in both totals, so the two differ only by the factors, never by which models they include. A model left out of the average (AIGFS) is in neither.
- **How snow is worked out** explains it: what a factor is, that the snow part of the adjusted water times the same hourly ratio is the adjusted snow, each model's factor, the station, and which models have none. NBM and RRFS send their own snowfall, but their adjusted snow uses the hourly ratio, so it says their snow can change by more or less than the factor.
- **No adjustment:** "No terrain adjustment is available here." with the raw total and no second figure. It shows when no factor is stored for the point, none is usable, the API couldn't read it, or the answer's adjustment is missing or invalid. The page doesn't say which.
- The storm headline, the 14 days, the model lines, the table and the daily email use raw numbers only. The charts have an adjusted likely range of their own ([ensemble terrain correction](ensemble-terrain-correction.md)).

## Architecture

- The API works out the factors' effect per hour ([ADR-0183](../architecture/adr/0183-adjusted-water-in-the-forecast-answer.md), [weather forecast API](weather-forecast-api.md)). The page makes no new call and only adds the hours up.
- `apps/web/lib/medi-api-client.ts` checks the answer. A model whose factor is missing, not a number, at or below 0 or above 10, or whose adjusted hours don't match the forecast's, keeps only its raw values. A bad `adjustment` drops every factor. Neither fails the forecast.
- `apps/web/app/forecast/terrain-adjustment.ts` (no React): `forecastTotals` adds up both totals. A model with an adjusted hour missing on a day counts raw for that day.
- `apps/web/app/forecast/snow-math.ts`: `terrainMathParagraphs`, the explanation's sentences.
- `apps/web/app/forecast/view.ts` puts both in the view; `SnowTotals` in `forecast-screen.tsx` draws the totals.
- Tests: `terrain-adjustment.test.ts` (the sums and sentences), `terrain-adjustment-page.test.tsx` (the page with a factor, without one, and with bad answers) and `lib/weather-forecast-client.test.ts`.
