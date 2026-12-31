# Terrain-adjusted snow chances

Mountain forecasts give too little water, so the chance of 6 or 12 inches reads low. When a nearby snow station gives the models a factor, the forecast page shows adjusted chances under the raw ones (MEDI-339, [ADR-0219](../architecture/adr/0219-terrain-adjusted-snow-chances.md)). Until the API stores station factors every answer has none, so nothing on the page changes yet.

One in, one out: this adds no screen, link, setting, store or endpoint. Nothing goes, because the adjusted chances only mean something next to the raw ones.

## Product

- **Where:** "Chance of snow by day". The three raw rows (1, 6 and 12 inches) are labelled "Raw", then three more rows are labelled "Adjusted for terrain". Adjusted numbers are not bold, so raw stays the main figure.
- **Explanation,** under the adjusted rows: before snow is worked out, each run's water is multiplied by its model's factor; the factor or their range; the station; and which ensembles have none.
- **One ensemble chosen with no factor,** while others have one: the raw rows and "No terrain adjustment is available for the GEM ensemble."
- **No factor at all,** or the fit can't be read: the raw rows alone, as before.
- Not adjusted: the chance bands, gusts, the day cards past day 7, the model lines, the AI summary and the daily email.

## API

`GET /weather/probabilities` adds, beside the values it already had:

- `daily[].adjustedSnow` and `daily[].adjustedSnowfall`: the day's chances and 10th, 50th and 90th percentile with the water adjusted. They equal `snow` and `snowfall` where there is no factor.
- `models[].adjustmentFactor`: left out when the ensemble has none.
- `adjustment`: `status` (`adjusted`, `no_fit`, `no_factor` or `unavailable`), `reason`, `stationName`, `from`, `to` and `modelsWithoutFactor` (ensemble ids).

## Architecture

- `apps/api/internal/weather/ensemble.go`: `ensembleParents` maps each ensemble to the forecast model whose factor it takes. `computeProbabilities` builds each member twice, raw and with its water scaled, and never changes the cached answer. The fit comes through the `StationFits` port ([ADR-0183](../architecture/adr/0183-adjusted-water-in-the-forecast-answer.md)), read from storage, so there is no extra Open-Meteo call. It also applies at another elevation.
- `apps/web/lib/medi-api-client.ts` drops a bad factor or bad adjusted chances and keeps the raw ones.
- `apps/web/app/forecast/probabilities.ts` picks the adjusted rows and writes the explanation; `charts.tsx` draws them.
- Tests: `ensemble_test.go`, `cmd/api/probabilities_test.go`, `probabilities.test.ts`, `probability-view.test.tsx` and `weather-forecast-client.test.ts`.
