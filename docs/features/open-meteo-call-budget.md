# Open-Meteo cache and daily call cap

Medi stays inside Open-Meteo's free tier of 10,000 calls a day. Looking at the same point again within an hour reuses the last answer, and Medi stops calling at 8,000 weighted calls a day. Decision: [ADR-0048](../architecture/adr/0048-open-meteo-cache-and-daily-call-cap.md).

## Product

- A point asked for twice within an hour makes one Open-Meteo call. Points within about 1 km and the same elevation (to the meter) share an answer.
- Two requests for the same point at the same moment make one call.
- Each call counts as its weighted cost, not as 1: Medi's 16-day, 5-model request counts as 25, and its 7-day ensemble request ([weather probabilities](weather-probabilities.md)) as 42. Both spend from the same cap, and ensemble calls may use at most half of it, so they can't stop the forecast.
- An elevation lookup when USGS fails ([elevation fallback](elevation-fallback.md)) counts as 1 and spends from the same cap.
- A dashboard row's snow and wind ([today's conditions](area-glance.md)) uses the point's cached forecast when there is one, at no cost; else a small request (hourly snowfall, gusts, precipitation and temperature, 2 days) that counts as 2, from the same cap, cached for an hour in its own `SnowWindCachingClient`.
  It asks for the water and temperature so its snow uses the same snow ratios as the forecast page ([ADR-0109](../architecture/adr/0109-snow-depth-from-model-water-and-snow-ratio.md)).
- The weather probabilities take their snow ratios from the point's full forecast through the forecast cache. The page has just asked for that forecast, so this normally costs nothing; when it isn't cached it costs one forecast call (25).
- Once the day's weighted calls would pass the cap, Medi makes no more calls until midnight UTC. The same happens after Open-Meteo answers that its daily limit is used up.
- While capped, a point fetched in the last 6 hours still gets that answer, with the time it was fetched. A point with no such answer gets a "daily limit reached" error, not a general failure.
- After a failed call, that point waits 1 minute before Medi calls again. After Open-Meteo's minute or hour limit, every point waits: 1 minute, or until the next hour starts. A point fetched in the last 6 hours still gets that answer.
- The count lives in memory: it starts at zero when the API restarts.

## Settings

| Variable                  | Default | Meaning                                               |
| ------------------------- | ------- | ----------------------------------------------------- |
| `MEDI_OPENMETEO_DAILYCAP` | `8000`  | Weighted calls allowed per UTC day; above 0, ≤ 10,000 |
| `MEDI_OPENMETEO_CACHETTL` | `1h`    | How long a point's answer is reused (a Go duration)   |

## How it works

- `internal/providers/openmeteo/cache.go`: `CachingClient` wraps the Open-Meteo client behind the weather service's `ForecastProvider` port. It holds up to 100 points, least recently used dropped first, and sets `FetchedAt` on each answer. Its rules live in a shared core that `EnsembleCachingClient` (`ensemble.go`) also uses, with its own 100 points.
- `internal/providers/openmeteo/budget.go`: `DailyBudget` counts weighted calls per UTC day. `apps/api/cmd/api/app.go` builds one and gives it to the forecast caching client and the snow and wind caching client whole and to the ensemble caching client as a share of half (`Share`, `weather.EnsembleCapShare`). `RequestCost` holds the cost formula. Each counted call logs `weighted_calls_today` at info level.
- `internal/providers/openmeteo/client.go` turns Open-Meteo's daily-limit 429 into `ErrUpstreamDailyLimit`.
- Callers check `errors.Is(err, openmeteo.ErrDailyLimit)`; `weather.Forecast.FetchedAt` says how old the data is.
- Tests: `cache_failure_test.go` (the waits after a failure), `cache_test.go` (reuse within the hour, one call for simultaneous requests, the cap, older answers, the 429, the size bound) and `budget_test.go` (cost formula, cap, midnight UTC reset with a fake clock, the 429 from the client).
