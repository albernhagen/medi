---
title: The dashboard's line per area reads the forecast cache, else makes a one-call Open-Meteo request
status: superseded by ADR-0132 (the glance reads the saved full forecast, never the small request); its small request's variables, 1-call cost and 25-calls-an-hour cap were earlier superseded by ADR-0109
date: 2026-12-26
---

# ADR-0072: The dashboard's line per area reads the forecast cache, else makes a one-call Open-Meteo request

## Context

MEDI-135 shows today's snow, strongest gust and avalanche danger in each row of `/areas`. A user may have 25 areas. The full forecast costs about 25 weighted Open-Meteo calls per point ([ADR-0048](0048-open-meteo-cache-and-daily-call-cap.md)), so 25 rows would cost 625 an hour for one user, against a daily cap of 8,000 shared by every caller.

Open-Meteo's `daily` sums would be the smallest request, but on 2026-12-26 at Snoqualmie they didn't match the sum of the hours for `ecmwf_aifs025_single` (0.52 against 0.90 inches), so the dashboard would contradict the forecast page.

## Decision

- A new route, `GET /areas/{id}/glance`, reads the caller's area (a new `Get` on the `areas.Store` port) and answers the weather and the avalanche danger, each with its own status, so one failing never hides the other.
- The weather part comes from a new `weather.TodayService`. It first reads the full forecast cache, without a call, under the key the forecast page uses: the point, its elevation, the forecast days and the time zone. The weather service and the today service share that one cache, built once in `cmd/api/app.go`.
- When the full forecast is not cached and fresh, the today service makes a small request: only hourly `snowfall` and `wind_gusts_10m`, 2 days, for the same five models at the same elevation. `RequestCost(2, 5, 2)` is 1 weighted call, spent from the shared `DailyBudget`. It has its own cache with the forecast cache's rules: an hour's reuse, stale answers up to 6 hours, failure pauses and one call per point.
- Today's totals are added up from the hours with the full forecast's day code (`mapDailyForecast`), leaving out a model whose day is partial. Open-Meteo's daily variables are not asked for.
- The avalanche part is the highest rating of the forecast's first rated day, from the existing avalanche service and its cache. Every answer without a rating keeps its own status and never becomes a level.
- When USGS and the fallback elevation both fail, the location service returns both errors, where [ADR-0061](0061-open-meteo-elevation-fallback.md) returned only USGS's. So a point refused at the daily limit is reported as `daily_limit`, on the dashboard and on the weather routes.
- The web server renders each row's line inside its own Suspense boundary and passes it into the client rows; the browser still never calls the API ([ADR-0032](0032-web-calls-api-from-the-server.md)).

## Consequences

- 25 areas cost at most 25 weighted calls an hour, and nothing for an area whose forecast page was opened in the last hour. A point whose USGS elevation lookup fails adds 1 call an hour for Open-Meteo's elevation.
- Worst case across users: the cache is per point, so the cost is 1 call per different point per hour, whoever asks. Using up the 8,000 calls takes about 333 different points refreshed every hour of the day, or 14 users with 25 areas each who all reload every hour, day and night. Medi is invite-only and each user has at most 25 areas, so the glance gets no share of its own, unlike the ensemble (ADR-0052), whose one request costs far more. At the limit the rows still show avalanche danger. Give it a share before the invite list passes about 10 people.
- With the small request, a model's day counts as partial only by its snowfall and gusts; with the full forecast, by every column the forecast page checks. A model whose temperature stops partway but whose snow doesn't can be left out of the page and kept on the dashboard. This is rare and affects one model at most.
- The weather service's constructor now takes the shared forecast cache (`NewWeatherServiceWithCache`); `NewWeatherService` still builds its own.
- Each glance is one Firestore document read. A rename or delete refreshes the page and reads every row's area again; the weather and avalanche parts then come from the caches.

## Alternatives considered

- **Ask for the full forecast per row.** 625 weighted calls for 25 areas, and it would fill the forecast cache with points nobody opened.
- **Open-Meteo's `daily` sums.** Cheapest, but they don't match the forecast page for every model.
- **One route for all of a user's areas.** One Firestore read instead of 25, but the slowest area would hold up the whole list, and the rows could not stream in one by one.
