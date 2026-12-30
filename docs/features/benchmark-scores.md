# Benchmark scores

A page at `/benchmark` shows how each weather model's water forecast did at the fixed benchmark sites, by model and days ahead (MEDI-369, [ADR-0186](../architecture/adr/0186-benchmark-site-scores.md)). The sites are the ones the nightly measured water job records ([BC forecast scores](bc-forecast-scores.md)): now Rogers Pass.

One in, one out: one new route and one new page; nothing is replaced. The page has no navigation link yet: it is reached by its address. The saved areas' scores route and the forecast page's accuracy section stay as they are, since they score one area for its owner.

## Product

- `GET /forecast-scores/benchmark`, signed-in users only (401 without a valid sign-in). It takes no parameters.
  - `minDays` (20) and `minMeasuredInches` (1): what a score needs before it has a ratio and correlation.
  - `sites`: one entry per site, in order, with `id`, `name`, `latitude`, `longitude`, `status`, `station`, `from`, `to`, `scores` and `sources`, in the same shapes as [forecast scores](forecast-scores.md).
  - `status` is `ok` (at least one model has a counted day), `no_scored_days` (a station is in range, but no day has both a measurement and a forecast yet), `no_station` (no station within 25 miles) or `unavailable` (a source failed for that site; the others are still answered).
- Which station: the nearest SNOTEL station within 25 miles; with none, the nearest British Columbia snow station within 25 miles. Rogers Pass uses a British Columbia station.
- The period: the 60 days ending yesterday on the station's calendar (UTC for a British Columbia station).
- The measured water for a day, at both networks: the larger of the gauge gain (precipitation) and the snow pillow gain (snow water), each the day's end-of-day reading minus the day before's, floored at 0; one gain alone where there is only one. With neither, the day is missing and is left out of every total and average, never counted as 0.
- The page lists each site under its name: the station, its distance and the period, a link to the station's page, and the British Columbia licence line where it applies. The table has a row per model and a column per days ahead (1, 2 and 3). Each cell shows forecast water as a share of measured water ("114%"), with the days counted and the correlation under it. A score withheld for fewer than 20 days or under 1 inch of measured water says "Not enough data" with its day count; a model with no counted days says "No data".
- A site with no counted days says "Rogers Pass has no scored days yet" instead of a table. A site with no station, or whose scores failed, says so in one sentence. A failed call says the scores didn't load.

## Architecture

- `apps/api/internal/forecastscore/benchmark.go`: `BenchmarkSites`, `Benchmark` and `Result.Scored`. Tests: `benchmark_test.go`.
- `apps/api/internal/forecastscore/sources/gains.go`: `GainsWater`, the larger-of-two measured water for SNOTEL (`WTEQ`, `PREC`) and British Columbia. Tests: `gains_test.go`; `benchmark_sites_test.go` keeps the site list in step with `measuredwater.BenchmarkSites`.
- `apps/api/cmd/api/benchmarkscores.go`: the handler and response types. `app.go` builds a second `forecastscore.Service` on the same station finder and Open-Meteo share.
- `apps/web/app/benchmark/`: the page, its view and its rules. `apps/web/lib/medi-api-client.ts`: `getBenchmarkScores` and `toBenchmarkScores`, which checks every field.

## Security

See [benchmark scores](../security/benchmark-scores.md).
