# Weather probabilities API

`GET /weather/probabilities?latitude=…&longitude=…` returns how likely snow, precipitation and wind are at a point in the US or Canada, from the GFS, ECMWF and GEM ensembles over the next 7 days. An ensemble runs the same model many times, so the spread of its runs (members) shows the range of outcomes. The forecast page's probability view calls it from the Next.js server ([probability-view.md](probability-view.md)). Decision: [ADR-0052](../architecture/adr/0052-ensemble-probabilities.md). Security notes: [weather-probabilities.md](../security/weather-probabilities.md).

One in, one out: adds one route and replaces none.

## Product

- `models` has each ensemble with data: `GfsEnsemble` (31 members with the control run), `EcmwfEnsemble` (51) and `GemEnsemble` (21). A model with no data is left out; the others stay. `combined` (id `All`) is every model's members together, each model weighted equally so ECMWF's 51 members don't outvote GEM's 21.
- `hourly.times` are the start of each hour in the point's time zone. For each model and hour: `snowTotal` and `precipitationTotal` (running totals from the first hour, in inches), `wind` and `gust` (mph). Each is the 10th, 25th, 50th, 75th and 90th percentile (`p10` to `p90`) with `members`, the count of members behind it, or `null` when no member has a value.
- `daily` has one entry per local date. `snow` is the chance, in percent, that the day's snowfall is at least 1, 6 and 12 inches; `gust` that the day's highest gust is at least 30 and 50 mph. Each has `atLeast`, `chance` and `members`. A day a model doesn't fully cover (past its run, or the last part day) has `chance: null` and `members: 0` for that model.
- Snow is snow depth worked out by Medi, not Open-Meteo's fixed 7 inches of snow per inch of water ([ADR-0109](../architecture/adr/0109-snow-depth-from-model-water-and-snow-ratio.md)). Each member's snowfall is divided by 7 and multiplied by the hour's snow ratio from the point's full forecast (`hourly.snowRatio` in [the forecast API](weather-forecast-api.md)), matched by time, before running totals, day totals and chances. An hour the forecast lacks uses 12. When the forecast fails, the probabilities still answer with 12 for every hour, and the API logs a warning.
- Totals are worked out inside each member before percentiles are taken, so `snowTotal` at the last hour is a total some member forecast, never a sum of hourly percentiles.
- GEM sent gusts as all null when checked on 2026-12-25, so gust numbers use the GFS and ECMWF members. A missing value is never counted as 0.
- `fetchedAt` says when the data came from Open-Meteo; `source` holds Open-Meteo's credit line.

## Errors

The same as `GET /weather/forecast`: 400 for bad coordinates, 404 `not_covered` outside the US and Canada, 503 `daily_limit` with `Retry-After` when the shared Open-Meteo daily cap is reached and nothing is cached, 502 when a provider fails or no ensemble has data.

## How it works

- `apps/api/internal/providers/openmeteo/ensemble.go`: the ensemble client, its decoder (columns by key pattern), its request cost (41.2 weighted calls, counting each member column as a model, as Open-Meteo does; ADR-0115) and `EnsembleCachingClient`, which shares the cache rules and the daily budget with the forecast's `CachingClient` (`cache.go`).
- `apps/api/internal/weather/ensemble.go`: `ProbabilityService` and the math: per-member running totals, day totals and day highest gusts, then weighted percentiles and chances.
- `apps/api/cmd/api/probabilities.go`: the handler and response types. `app.go` builds one daily budget and gives it to both the weather and the probability service, and gives the probability service the weather service (its `ForecastSource` port) for the snow ratios. That service reads the shared forecast cache, so the forecast the page just asked for is reused; the forecast is asked for only after the ensemble answers.
- Tests: `internal/weather/ensemble_test.go` (fixture shape, totals before percentiles where the two orders differ, equal weight, a model with no data, a missing hour, a part day, snow ratios matched by time, ratio 12 when the forecast fails), `internal/providers/openmeteo/ensemble_test.go` (decoding, the request, a daily-limit 429, cost, no ensemble call once the shared cap is reached) and `cmd/api/probabilities_test.go` (the route end to end, errors and the Swagger listing).
- The fixture `internal/weather/testdata/openmeteo_ensemble_response.json` keeps 51 hours. `go test -tags integration -run TestCaptureSnapshots/openmeteo_ensemble ./cmd/snapshot/` in `apps/api` refreshes it from the live host, trimmed to the same length.
