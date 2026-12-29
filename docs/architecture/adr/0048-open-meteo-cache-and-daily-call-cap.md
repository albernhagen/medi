---
title: Cache Open-Meteo forecasts and cap weighted calls per UTC day
status: proposed; its 1-hour cache, 6-hour stale answers, 100 cached points, in-memory count and rounded-up cost formula superseded by ADR-0115
date: 2026-12-25
---

# ADR-0048: Cache Open-Meteo forecasts and cap weighted calls per UTC day

## Context

Medi gets its model forecasts from Open-Meteo's free, non-commercial tier: 600 calls a minute, 5,000 an hour and 10,000 a day. Andy (2026-12-24): using up the daily limit should never happen. Once it is used up, Open-Meteo answers `429` with `"Daily API request limit exceeded"` for the rest of the day.

One HTTP request can count as several calls. Open-Meteo's pricing page says more than 10 variables, or more than 2 weeks of data, counts as a multiple, with fractions. It does not say how models or ensemble members count. `docs/product/research.md` measured 18.2 to 40.8 weighted calls for Medi's multi-model requests. Before this change the weather service called the Open-Meteo client directly on every forecast, with no cache and no count.

## Decision

- A caching client (`openmeteo.CachingClient`) sits between the weather service and the Open-Meteo client. It implements the same port (`weather.ForecastProvider`), and `NewWeatherService` builds it in place of the bare client, so nothing calls Open-Meteo except through it.
- **Cache.** A point's answer is reused for 1 hour (`MEDI_OPENMETEO_CACHETTL`). The key is the latitude and longitude rounded to 2 decimals (about 1.1 km), the elevation rounded to the meter, the day count, the time zone and the model list. The rounded point is what Open-Meteo is asked for, so every request that shares an answer asked for the same thing. The cache holds at most 100 points (one answer decodes to about 1 MB), dropping the least recently used.
- **One call for requests that arrive together.** A second request for a point that is already being fetched waits for that call and gets its answer or error.
- **Weighted cost.** Before each call the client works out its cost from the request, rounding up where the pricing page is unclear:

  `cost = ceil( max(1, variables × models / 10) × ceil(days / 14) )`

  Each model's variables count as separate variables, and every started 2-week block counts in full. Medi's request (20 hourly and 5 daily variables, 7 models, 16 days) costs `ceil(17.5 × 2) = 35`. Similar requests measured 18.2 to 40.8, so a call can cost a little more than is counted. The gap between the cap and 10,000 covers that: 228 calls at 40.8 are about 9,300.

- **Daily cap.** A shared counter (`openmeteo.DailyBudget`) refuses a call that would take the day's weighted calls past the cap: 8,000 by default (`MEDI_OPENMETEO_DAILYCAP`, at most 10,000). The count starts again at midnight UTC. A refused call is not counted. A call that fails after it was sent stays counted, because Open-Meteo may have counted it. Each counted call logs `weighted_calls_today`.
- **Open-Meteo's own 429.** The client turns a `429` whose body has `"Daily API request limit exceeded"` into `openmeteo.ErrUpstreamDailyLimit`. The caching client then tells the budget, which allows no call until the next midnight UTC. A minute or hour 429 is a `RateLimitError`, a failure and not a daily limit.
- **After a failure.** Failed calls spend the budget, so retries must not repeat them. A failed point makes no new call for 1 minute. A minute 429 stops every point for 1 minute, and an hour 429 stops every point until the next hour starts. Requests in that time get the older answer or the same error, and cost nothing.
- **When capped, refused or failed.** The caching client serves the point's last answer if it is under 6 hours old; `ForecastAPIResponse.FetchedAt`, carried into `weather.Forecast.FetchedAt`, says when it was fetched. With no such answer it returns the failure, or for the daily limit `*openmeteo.DailyLimitError` (next reset time, and whether Open-Meteo refused). `errors.Is(err, openmeteo.ErrDailyLimit)` tells it apart from other failures through the weather service's wrapping.
- **Shared counter.** `DailyBudget` is its own type so the ensemble client can spend from the same instance, since both draw on the same 10,000.

## Consequences

- The count and the cache live in memory. They start again when the API restarts, so a restart late in a day could let Medi spend up to another full cap. That is fine for the local stack. M8 (deployment) must keep the count somewhere shared by every API instance, or the cap does not hold.
- The formula is an estimate. If Open-Meteo counts models or days differently, the cap is off by that factor; refresh it from a measured request and the 429 handling still stops calls if the estimate is low.
- At 35 per request, the 8,000 cap allows about 228 uncached requests a day.
- Forecasts can be up to 1 hour old normally, and up to 6 hours old when the cap is reached or Open-Meteo fails. Anything that shows a forecast should show `FetchedAt` when it is old.
- Coordinates sent to Open-Meteo move by up to about 550 m from the requested point. Elevation is still sent, and the models' grids are 3 km or coarser.
- No route maps `ErrDailyLimit` to a response yet: no route serves forecasts today. The route that does should answer it distinctly (for example 503 with a retry time) rather than as a 500.
- `cmd/snapshot`, a tool run by hand behind the `integration` build tag to refresh test fixtures, still calls the bare client's `GetForecastRaw`. Its one call a run is not counted.
- A cache time set above 6 hours acts as 6 hours, because older answers are dropped.
