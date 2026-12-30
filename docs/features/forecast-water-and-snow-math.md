# Forecast water and the snow math

The forecast page shows how much water each model forecasts beside its snow, and explains how Medi turns that water into snow (MEDI-327). Andy asked on 2026-12-29: "Is there a way to include water in the forecast? And to also show/explain this math?" The method itself is [ADR-0109](../architecture/adr/0109-snow-depth-from-model-water-and-snow-ratio.md) and is unchanged.

One in, one out: this adds one API field (`hourly.snowRatioSource`) and no screen, link, setting or store. Nothing goes, because the field only explains numbers the page already shows.

## Product

- **Snow by model table.** Under each model's snow for a day, a smaller quiet line gives its water for the same hours in inches to two decimals, rain included. A last row, Average, gives the average of the models' snow and water for each day. Water sits in the same cell rather than in extra columns, so five days still fit a 360 px phone and seven fit desktop. A model with no water value for any hour of the day shows a dash, read as "no data", never 0. The Average row's water is the average over the models that have a snow total that day, the same models as its snow.
- **The stake.** Under the snow total reading, a worked example from the average of the models' water: "This hour's water, average of the models: 0.21 in × 14.4 = 3.0 in of snow". The ratio is shown to one decimal and the sum is worked from the two numbers shown, so it adds up. It can differ a little from the average snow in the reading above, because that is the average of each model's own snow and NBM's snow is its own. When part of the water is rain it says "0.30 in, part rain" (or "all rain") with no sum. A dry hour or missing water shows no line.
- **How snow is worked out.** A native disclosure under the table opens in place. It says snow is water times a snow ratio; colder snow is lighter, so the ratio is higher (15 at 20°F down to 6 at 34°F); where the ratio came from over the table's days (NBM's own ratio, the models' temperature or the default of 12, with hour counts) and its range; that NBM's snow is NBM's own (only when NBM came back); and that water includes rain, so water times the ratio can be more than the snow shown. It ends with how the [terrain-adjusted total](terrain-adjusted-total.md) is worked out (MEDI-358).
- An API from before this change sends no ratio source. The page still loads; the explanation says the forecast didn't say where the ratio came from.

## Architecture

- API: `apps/api/internal/weather/snowratio.go` returns a source beside each hour's ratio (`snowRatios`); `HourlyForecast.SnowRatioSource` carries it, and `apps/api/cmd/api/weather.go` writes `hourly.snowRatioSource`, one string per time. It reads the answer already fetched: no new Open-Meteo call or field. See [weather forecast API](weather-forecast-api.md).
- Web: `apps/web/lib/medi-api-client.ts` checks both arrays are one per hour; an unknown source becomes null. `apps/web/app/forecast/forecast.ts` adds each model's hourly water, the average water, and the ratio and source per hour, and each model's water per day (`waterOver`). `stake.ts` builds the table's water cells, the average row and the stake line.
- Every sentence of the explanation and the stake line is in `apps/web/app/forecast/snow-math.ts`. A change of method needs only that file and the API.
- Tests: `apps/api/internal/weather/snowratio_test.go`, `apps/api/cmd/api/weather_test.go` (one Open-Meteo call per answer), `apps/web/app/forecast/snow-math.test.ts`, `stake.test.ts` and `lib/weather-forecast-client.test.ts`.
