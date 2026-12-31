# Open-Meteo cache and daily call cap

Medi stays inside Open-Meteo's free tier of 10,000 calls a day. A point's forecast is fetched once and reused by everyone for 3 hours (ensembles for 6), even after the API restarts, and Medi stops calling at 8,000 weighted calls a day. Decisions: [ADR-0048](../architecture/adr/0048-open-meteo-cache-and-daily-call-cap.md), [ADR-0115](../architecture/adr/0115-open-meteo-answers-and-daily-count-in-firestore.md).

## Product

- A point asked for twice within 3 hours makes one Open-Meteo call, whoever asks: two users, the forecast page and the area list, or the API and the morning email. Points within about 1 km and the same elevation (to the meter) share an answer. Ensembles are reused for 6 hours. After midnight at the point, the first request makes a new call, so the first day shown is always today.
- Answers are saved in Firestore, so this holds when the API restarts between two requests.
- Two requests for the same point at the same moment in one process make one call.
- Each call counts as its weighted cost, not as 1: `max(1, variables × models / 10) × max(1, days / 14)`, matching what Open-Meteo charges. Medi's 14-day forecast is three requests: 8 for the eight models, 1.1 for the point's conditions and 1 for the wind and temperature aloft that the snow ratio needs ([ADR-0278](../architecture/adr/0278-fitted-fallback-snow-ratio.md)). Its two 14-day ensemble requests ([weather probabilities](weather-probabilities.md)) count as 32.8 and 30.9 ([ADR-0341](../architecture/adr/0341-ensemble-temperature-on-both-requests.md)). All spend from the same cap, and ensemble calls may use at most half of it, so they can't stop the forecast.
- An elevation lookup when USGS fails ([elevation fallback](elevation-fallback.md)) counts as 1 and spends from the same cap.
- An area's forecast scores ([forecast scores](forecast-scores.md)) make one Previous Runs request per SNOTEL station a day, 10.6 weighted calls, from their own share: a tenth of the cap (`forecastScoresCapShare`, [ADR-0160](../architecture/adr/0160-forecast-scores.md)).
- The digest's one-off water history backfill ([score backfill](score-backfill.md)) makes one Previous Runs request per saved point, 21.3 weighted calls, once per point, from its own share of the digest's cap: 300 of 1,500 (`backfillCap`, [ADR-0182](../architecture/adr/0182-previous-runs-backfill.md)), counted in Firestore in `backfillOpenMeteoCalls`. It never spends from the API's cap, so it can't stop a page's forecast, and no page load makes a backfill call.
- The digest also gets a forecast for each area with the [snow alert](snow-and-weather-alerts.md) on that has none saved from the last 3 hours, from the digest's 1,500. The emails and this step together read at most 60 points a run.
- The benchmark command ([benchmark site forecasts](benchmark-sites.md)) asks for 15 days, counts 71 weighted calls a site, and has its own cap of 450 a day, counted in `benchmarkOpenMeteoCalls` ([ADR-0237](../architecture/adr/0237-benchmark-site-forecasts.md)). It never spends from the API's cap. With the digest's 1,500, all three caps come to 9,950.
- An area's glance on the Areas page ([today's conditions](area-glance.md)) uses the point's full forecast: the page's cache, else the forecast saved in Firestore, at no cost. Only a forecast not saved in the last 3 hours costs calls (the forecast and the wind and temperature aloft, 9 weighted calls, no conditions), from the glance's own share: a quarter of the cap (`weather.GlanceCapShare`, [ADR-0132](../architecture/adr/0132-area-glance-reads-the-saved-forecast.md)). The small snow and wind request (`SnowWindCachingClient`) has no caller any more.
  It asks for the water and temperature so its snow uses the same snow ratios as the forecast page ([ADR-0109](../architecture/adr/0109-snow-depth-from-model-water-and-snow-ratio.md)).
- The weather probabilities take their snow ratios from the point's full forecast through the forecast cache. The page has just asked for that forecast, so this normally costs nothing; when it isn't cached it costs one forecast (10.1).
- Once the day's weighted calls would pass the cap, Medi makes no more calls until midnight UTC. The same happens after Open-Meteo answers that its daily limit is used up. The API's count is kept in Firestore, so a restart doesn't start it again at zero. When that count can't be read or written, no call is made.
- While capped, or when a call fails, a point fetched in the last 12 hours still gets that answer, with the time it was fetched. A point with no such answer gets a "daily limit reached" error, not a general failure.
- After a failed call, that point waits 1 minute before Medi calls again. After Open-Meteo's minute or hour limit, every point waits: 1 minute, or until the next hour starts.
- If Firestore is down or slow, forecasts still load: a saved answer read or write gives up after 1 second each.
- The forecast page says when its data was fetched only when it is older than 3 hours.

## Settings

| Variable                          | Default | Meaning                                                                     |
| --------------------------------- | ------- | --------------------------------------------------------------------------- |
| `MEDI_OPENMETEO_DAILYCAP`         | `8000`  | Weighted calls allowed per UTC day; above 0, ≤ 10,000                       |
| `MEDI_OPENMETEO_CACHETTL`         | `3h`    | How long a forecast (and the snow and wind request) is reused (Go duration) |
| `MEDI_OPENMETEO_ENSEMBLECACHETTL` | `6h`    | How long an ensemble is reused                                              |
| `MEDI_OPENMETEO_STALETTL`         | `12h`   | Oldest answer served when a call is refused or fails; ≥ both cache times    |

The web page's note uses 3 hours (`FORECAST_CACHE_HOURS` in `apps/web/app/forecast/forecast.ts`); change it with `MEDI_OPENMETEO_CACHETTL`.

## How it works

- `internal/providers/openmeteo/cache.go`: `CachingClient` wraps the Open-Meteo client's raw forecast call behind the weather service's `ForecastProvider` port. Its rules live in a shared core that `EnsembleCachingClient` (`ensemble.go`) also uses. Each holds up to 20 answers in memory, least recently used dropped first, and sets `FetchedAt` on each answer.
- `internal/providers/openmeteo/store.go`: the `Store` port. The core reads it after memory and before Open-Meteo, and writes each new raw body to it. The key names the whole request: point, days, time zone, every variable and every model.
- `internal/providers/openmeteo/firestoreanswers`: the Firestore adapter. One document per request in `openMeteoAnswers`, its ID the SHA-256 of the key, holding the gzipped body, `fetchedAt` and `expiresAt` (24 hours later, for a TTL policy).
- `internal/providers/openmeteo/budget.go`: `DailyBudget` counts weighted calls per UTC day. `apps/api/cmd/api/app.go` builds one, backs it with `firestoreopenmeteo.NewAPI` (collection `apiOpenMeteoCalls`), and gives it to the forecast and snow and wind caching clients whole and to the ensemble caching client as a share of half (`Share`, `weather.EnsembleCapShare`). The digest has its own, in `digestOpenMeteoCalls`; its overview table reads the same today service over the digest's forecast cache, so it calls Open-Meteo only when the area's forecast itself failed, from a quarter of the digest's cap. `RequestCost` holds the cost formula. Each counted call logs `weighted_calls_today` at info level, and the client logs `X-RateLimit-Cost` beside its estimate.
- `internal/providers/openmeteo/client.go` turns Open-Meteo's daily-limit 429 into `ErrUpstreamDailyLimit`.
- Callers check `errors.Is(err, openmeteo.ErrDailyLimit)`; `weather.Forecast.FetchedAt` says how old the data is.
- Tests: `cache_failure_test.go` (the waits after a failure), `cache_test.go` (reuse for 3 hours, one call for simultaneous requests, the cap, older answers, the 429, the size bound), `store_test.go` (reuse across processes, the store's timeouts and failures, keys that change with the request), `budget_test.go` (cost formula against the four measured requests, cap, midnight UTC reset with a fake clock), `firestoreanswers_test.go` and `firestoreopenmeteo_test.go` (the API's count across a restart).
