# Forecast water and the snow math

The forecast page says what kind of snow falls in one word, shows how much water each model forecasts under its snow, and explains how Medi turns that water into snow (MEDI-327, MEDI-426). Andy asked on 2026-12-29: "Is there a way to include water in the forecast? And to also show/explain this math?" The method itself is [ADR-0109](../architecture/adr/0109-snow-depth-from-model-water-and-snow-ratio.md), with the ratio for hours NBM doesn't cover fitted by [ADR-0274](../architecture/adr/0274-fitted-fallback-snow-ratio.md) (MEDI-337). On the same day Andy said the ratio under a day's snow is "hard to know what that means or why I care", and that two different totals for precipitation and snow "doesn't seem intuitive". So snow is the headline number, and water is always worded as what the snow is made from (MEDI-426).

One in, one out: this adds one API field (`hourly.snowRatioSource`) and no screen, link, setting or store. Nothing goes, because the field only explains numbers the page already shows. The snow type word (MEDI-426) adds no screen, link, setting, store or endpoint.

## Product

- **Snow type.** One word for the snow on each of the 14 days and for the next storm, from the middle snow ratio: the models' average snow over their average water that fell as snow.

  | Inches of snow per inch of water | Word       |
  | -------------------------------- | ---------- |
  | under 8                          | Wet        |
  | 8 to under 11                    | Dense      |
  | 11 to under 15                   | Average    |
  | 15 to under 20                   | Light      |
  | 20 and over                      | Very light |
  - Under 0.5″ of average snow there is no word. With rain the word is "Rain and snow", or "Rain" when the day says "No snow". A day has rain when the middle (median) model has at least 0.01″ of it, so one model's rain doesn't turn a snowy day into a rainy one.
  - The word counts the models the day's snow does: in consensus, with the whole day. With no model that splits its water into snow and rain there is no word, never a guess.
  - Pressing, focusing or hovering the word shows its numbers in one line: "0.8″ of water at about 14 to 1 makes 11″ of snow". With rain: "0.30″ of rain, and 0.5″ of water at about 9 to 1 makes 4.5″ of snow". Water has two decimals under 0.5″ and one from there; snow has one under 10″.
  - A storm that runs past day 7 has no word: its headline is a range and no single total ([days 8 to 14](long-range-chances.md)), so there is no sum to give.
  - The [daily email](daily-digest.md) shows the same word beside each day's snow.

- **Water is an ingredient.** No heading sets a water total beside a snow total. Water that fell as snow reads "Water in it: 0.8″". Where a table of water stays, it is named "Water (rain and melted snow)", and its note says "Water is smaller than snow because an inch of water makes about 10 to 20 inches of snow." The season snowpack's note says the same of its depth, and that new snow settles.
- **Snow by model table.** Under each model's snow for a day, a smaller quiet line gives its water for the same hours in inches to two decimals, rain included. The note above the table names it. The table has no snow type column: with the water and five days it doesn't fit at 360 px. A last row, Average, gives the average of the models' snow and water for each day. Water sits in the same cell rather than in extra columns, so five days still fit a 360 px phone and seven fit desktop. A model with no water value for any hour of the day shows a dash, read as "no data", never 0. The Average row's water is the average over the models that have a snow total that day, the same models as its snow.
- **The stake.** Under the snow total reading, a worked example from the average of the models' water: "This hour's snow, average of the models: 3.0″. Water in it: 0.21″, at 14.4 to 1". The ratio is shown to one decimal and the sum is worked from the two numbers shown, so it adds up. It can differ a little from the average snow in the reading above, because that is the average of each model's own snow and NBM's snow is its own. When part of the water is rain it says "Water (rain and melted snow) this hour, average of the models: 0.30″, part rain" (or "all rain") with no sum. A dry hour or missing water shows no line.
- **How snow is worked out.** A native disclosure under the table opens in place. It says snow is water times a snow ratio; why the water is the smaller number, with an example; what makes snow light (air near 10°F about 1,300 ft up, ratio about 15) and what lowers the ratio (warmer or much colder air, wind, and temperatures near freezing at the ground); where the ratio came from over the table's days (NBM's own ratio, the models' temperature with the temperature and wind aloft, or the default of 12, with hour counts) and its range; that NBM's snow is NBM's own (only when NBM came back); and that water includes rain, so water times the ratio can be more than the snow shown. It ends with how the [terrain-adjusted total](terrain-adjusted-total.md) is worked out (MEDI-358).
- An API from before this change sends no ratio source. The page still loads; the explanation says the forecast didn't say where the ratio came from.

## The ratio where NBM has none

NBM's own ratio comes first, for each 6-hour block that is cold and wet enough. Every other hour (most of Canada, days 12 to 14, warm or nearly dry blocks) uses one rule, `fittedSnowRatio`:

`13.62 + 0.108 × S + 0.0256 × A − 0.0233 × (A − 10)² − 0.0081 × W`, limited to 5 to 25.

- `S` is the older curve's ratio for the models' median surface temperature: 15 at 20°F or colder, 13 at 25°F, 9 at 30°F, 6 at 34°F or warmer. Above 28°F, where there is no clean NBM ratio to fit, `S` stays at its 28°F value and the ratio then drops by as much as the curve does.
- `A` is the temperature (°F, held between -10 and 30) and `W` the wind (mph) 400 m above the point, from GFS, on a straight line between the two pressure levels around that height.
- An hour with no GFS air above it uses the older curve alone. An hour with no surface temperature uses 12.

At 20°F at the ground with 10°F and no wind aloft it gives 15.5; at 24°F with 25°F and 40 mph aloft, 10.1. On the held-out maritime points its average is 6.6% below NBM's. Its limits are in the ADR: it still misses a single 6-hour block by about 2 on average.

## Architecture

- API: `apps/api/internal/weather/snowratio.go` returns a source beside each hour's ratio (`snowRatios`); `HourlyForecast.SnowRatioSource` carries it, and `apps/api/cmd/api/weather.go` writes `hourly.snowRatioSource`, one string per time. The air above the point comes from a small third request (`UpperAir` on the forecast answer, 1.2 weighted calls, [call budget](open-meteo-call-budget.md)); `upperair.go` reads it at 400 m above the ground. See [weather forecast API](weather-forecast-api.md).
- Web: `apps/web/lib/medi-api-client.ts` checks both arrays are one per hour; an unknown source becomes null. `apps/web/app/forecast/forecast.ts` adds each model's hourly water, the average water, and the ratio and source per hour, and each model's water per day (`waterOver`). `stake.ts` builds the table's water cells, the average row and the stake line.
- Every sentence of the explanation and the stake line is in `apps/web/app/forecast/snow-math.ts`, with the snow type's limits, words and line (`snowType`). A change of method needs only that file and the API. `day-strip.ts` and `storm.ts` give it each model's snow and water; `snow-type-word.tsx` draws the word and opens its line.
- The email picks its word in Go, `apps/api/internal/weather/snowtype.go`, with the same limits. `snow-math.test.ts` reads that file and fails when they differ from the page's.
- Tests: `apps/api/internal/weather/snowratio_test.go`, `upperair_test.go`, `snowratiofit_test.go` (works the rule's constants out again from the committed data and checks the held-out points), `apps/api/cmd/api/weather_test.go` (one Open-Meteo call per answer), `snowtype_test.go`, `apps/web/app/forecast/snow-math.test.ts`, `snow-type-word.test.tsx`, `stake.test.ts` and `lib/weather-forecast-client.test.ts`.
