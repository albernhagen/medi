# Terrain-adjusted snow chances and bands

Mountain forecasts give too little water, so the chance of 6 or 12 inches reads low. When a nearby snow station gives the models a factor, the forecast page shows adjusted chances under the raw ones (MEDI-339, [ADR-0219](../architecture/adr/0219-terrain-adjusted-snow-chances.md)), and the likely range adjusted the same way (MEDI-633, [ADR-0266](../architecture/adr/0266-adjusted-chance-bands.md)). Until the API stores station factors every answer has none, so nothing on the page changes yet.

One in, one out: this adds no screen, link, setting, store or endpoint. Nothing goes, because the adjusted chances and bands only mean something next to the raw ones.

"Raw" on the page means before the station factor. Those numbers already come from members anchored to their parent model ([weather probabilities](weather-probabilities.md), [ADR-0330](../architecture/adr/0330-ensemble-members-anchored-to-their-parent-model.md)). The station factor was fitted to the parent's water, so it is applied once, after the anchor. The API's fields that start with `raw` are the members before the anchor.

## Product

- **Where:** "Chance of snow by day". The three raw rows (1, 6 and 12 inches) are labelled "Raw", then three more rows are labelled "Adjusted for terrain". Adjusted numbers are not bold, so raw stays the main figure.
- **Explanation,** under the adjusted rows: before snow is worked out, each run's water is multiplied by its model's factor; the factor or their range; the station; and which ensembles have none.
- **Adjusted bands:** a chart headed "Snow total, adjusted for terrain", right under "Snow total" and on the same scale. It draws the chosen ensemble's adjusted bands and gives their likely range at the stake. The model lines are not adjusted, so they stay on the raw chart. It opens and closes with "Snow total". With "Show the likely range" off it stays in place and says "The likely range is off."
- The adjusted chances and bands come from the same runs, so they agree. The page shows both or neither.
- **One ensemble chosen with no factor,** while others have one: the raw rows and bands, and "No terrain adjustment is available for the GEM runs."
- **No factor at all,** or the fit can't be read: the raw rows and bands alone, as before.
- Not adjusted: gusts, the day cards, the model lines, the AI summary and the daily email.

## API

`GET /weather/probabilities` adds, beside the values it already had:

- `daily[].adjustedSnow` and `daily[].adjustedSnowfall`: the day's chances and 10th, 50th and 90th percentile with the water adjusted. They equal `snow` and `snowfall` where there is no factor.
- `hourly.adjustedSnowTotal` and `hourly.adjustedPrecipitationTotal`, on each model and `combined`: the percentiles of the running totals with the water adjusted, in the shape of `snowTotal`. Left out when no ensemble behind them has a factor. The page doesn't draw the precipitation one.
- `models[].adjustmentFactor`: left out when the ensemble has none.
- `adjustment`: `status` (`adjusted`, `no_fit`, `no_factor` or `unavailable`), `reason`, `stationName`, `from`, `to` and `modelsWithoutFactor` (ensemble ids).

## Architecture

- `apps/api/internal/weather/ensemble.go`: `ensembleParents` maps each ensemble to the forecast model whose factor it takes. `computeProbabilities` builds each member three times, raw, anchored, and anchored with the station factor, and never changes the cached answer. `summarize` takes the adjusted day chances and running totals from the same scaled members. The fit comes through the `StationFits` port ([ADR-0183](../architecture/adr/0183-adjusted-water-in-the-forecast-answer.md)), read from storage, so there is no extra Open-Meteo call. It also applies at another elevation.
- `apps/web/lib/medi-api-client.ts` drops a bad factor, bad adjusted chances or bad adjusted bands and keeps the raw ones.
- `apps/web/app/forecast/probabilities.ts` picks the adjusted rows and bands and writes the explanation; `charts.tsx` draws them, the bands with the raw chart's own `SnowChart`.
- Tests: `ensemble_test.go`, `cmd/api/probabilities_test.go`, `probabilities.test.ts`, `probability-view.test.tsx` and `weather-forecast-client.test.ts`.
