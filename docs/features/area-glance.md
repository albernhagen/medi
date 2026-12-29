# Today's conditions on the dashboard

Each row on `/areas` shows today's snow, strongest gust and avalanche danger for the area, so a user can compare areas before opening one (MEDI-135). One API route, `GET /areas/{id}/glance`, combines the weather and avalanche services for one saved area.

One in, one out: nothing is replaced. The rows gain one line, and the API gains one route.

## Product

- **The line:** under the coordinates, two short lines:
  - Snow and wind: "Snow today 1.4 in, gusts 34 mph". When the models disagree (the high is more than twice the low and over 1 inch above it): "Snow today 0.5 to 3.0 in, models disagree". When the high rounds to 0.0: "No snow today". When no model has all of today: "Snow: no model has all of today", never 0.
  - Avalanche danger: "Danger on the forecast day: 3 Considerable", with the danger colour as a small square beside the number and word. When the center names the day, so does the line, as on the forecast page: "Danger for Saturday: 4 High". US forecasts give no date, and an evening one already covers tomorrow, so the line never calls their day "today".
- **Warning:** when the center has a special public avalanche warning out and its forecast hasn't expired, the row says "Avalanche warning in effect" in bold above the danger line, with no danger colour. The text is on the forecast page. Only forecasts that come through Avalanche Canada carry warnings so far; US ones are MEDI-165.
- **Answers without a rating** are quiet text with no danger colour, each its own sentence: expired, off-season, no zone, no forecast today, no rating, early season, a summary with no rating, and "The avalanche forecast is on the center's site" for a center that publishes only on its own site (with "Whole zone: 2 Moderate" when avalanche.org's map has a rating). "No rating" and "early season" never become a level.
- **One part fails:** the other still shows: "Today's snow and wind didn't load." or "The avalanche forecast didn't load." When the whole line fails (the API is down), the row says "Today's conditions didn't load." The other rows are not affected.
- **Daily limit:** when Open-Meteo's daily calls are used up and nothing recent is cached, the rows show only the avalanche danger, and one sentence under the list says so for the whole page.
- **Loading:** each row's line streams in on its own, so a slow area doesn't hold up the list. Until then a two-line placeholder takes its space, so the rows don't jump.
- The line wraps on a 360 px screen; the page never scrolls sideways.

To check it: `docker compose up --build`, sign in, add two areas, open `/areas`. Each row shows its line; open one area's forecast and back, and the dashboard reuses that forecast.

## API

`GET /areas/{id}/glance`, signed in, for the caller's own area. Another user's area, a missing one and an ID that can't be an area all answer 404 `not_found`; the store being down answers 503 `areas_unavailable`. Otherwise it is always 200 with `Cache-Control: no-store`:

```json
{
  "areaId": "q3Xk9TzP2mLwR8sVb1Yc",
  "weather": {
    "status": "ok",
    "date": "2026-12-26",
    "timeZone": "America/Denver",
    "fetchedAt": "2026-12-26T15:00:00Z",
    "snow": { "low": 0.5, "middle": 1.4, "high": 3.0 },
    "noSnow": false,
    "modelsDisagree": true,
    "gustMph": 34
  },
  "avalanche": {
    "status": "rated",
    "level": 3,
    "rating": "considerable",
    "day": "tomorrow",
    "date": "2026-12-27",
    "dayName": "Saturday",
    "center": "Avalanche Canada",
    "expiresAt": "2026-12-27T00:00:00Z",
    "warning": false,
    "forecastUrl": "https://avalanche.ca/forecasts/..."
  },
  "source": {
    "name": "Open-Meteo",
    "url": "https://open-meteo.com/",
    "licence": "CC BY 4.0",
    "licenceUrl": "..."
  }
}
```

- `weather.status` is `ok`, `daily_limit` (with `resetAt`), `not_covered` or `failed`. Only `ok` has values.
- `avalanche.status` is `rated`, `no_rating`, `early_season`, `summary`, `expired`, `link_only`, `no_zone`, `off_season`, `no_forecast` or `failed`. Only `rated`, and `link_only` with the zone's map rating, have a `level`.

### How today's snow and wind are worked out

- **Today** is the date in the area's time zone (the offline time zone lookup), the same zone the forecast page uses.
- **Each model's day** is added up from its hours with the code the full forecast uses for a day (`mapDailyForecast` in `apps/api/internal/weather/service.go`): the sum of the hourly snowfall and the strongest hourly gust. A model whose day is partial (values for only some hours) is left out, as on the forecast page. Open-Meteo's own `daily` sums are never asked for: on 2026-12-26 at Snoqualmie, `ecmwf_aifs025_single` gave 0.90 inches from the hours against 0.52 from `daily`.
- **Snow depth:** each model's hourly snowfall is worked out from its water with the same hourly snow ratio as the forecast page ([ADR-0109](../architecture/adr/0109-snow-depth-from-model-water-and-snow-ratio.md)), so the line and the page give the same snow for today. The small request asks for each model's `precipitation` and `temperature_2m` for this, and starts at the same local midnight as the full forecast, so its 6-hour ratio blocks line up.
- **Across models:** snow is the low, middle (median) and high of the models with the whole day. Gusts are the middle of those models' strongest gusts. AIFS has no gusts (its column is all nulls, unit `"undefined"`), and NBM has no values outside its area: both are normal and leave the model out, never 0.
- With the small request, a model's day is partial only by its snowfall and gust hours; with the cached full forecast, by every column the forecast page checks.

### Open-Meteo calls

The daily limit must never run out (ADR-0072):

1. If the area's full forecast is cached and under an hour old (the forecast page asked for it), it is used. No call, no budget spent.
2. Otherwise the API makes the small request: only the hourly `snowfall`, `wind_gusts_10m`, `precipitation` and `temperature_2m`, 2 days, for its own list of five models (NBM, ECMWF, AIFS, GFS, GEM; the forecast's other three are not asked for here, MEDI-275) at the same elevation. `RequestCost(4, 5, 2)` is 2 weighted calls, spent from the shared `DailyBudget` (ADR-0109 raised it from 1). Its answer is cached for 3 hours, in memory and Firestore (ADR-0115), with the same stale answers, failure pauses and one call per point as the forecast's cache.
3. If that call can't be made (daily limit or failure), a cached full forecast up to 12 hours old is used; else the weather part says `daily_limit` or `failed`.

25 areas cost at most 50 weighted calls an hour, against 625 if each row asked for the full forecast. A point whose USGS elevation lookup fails adds 1 call an hour for Open-Meteo's elevation. When that call is refused at the limit, the answer is `daily_limit` too.

## Architecture

- **API domain:** `internal/weather/today.go` (`TodayService`: the cache check, the small request and the day's totals) and `internal/avalanche/glance.go` (`Glance`: the highest rating of the first rated day, and the status of every answer without one). Both have unit tests with fakes and a fixed clock.
- **API adapters:** `internal/providers/openmeteo` gains `Client.GetSnowWind`, `SnowWindCachingClient` (its own cache, the shared budget) and `CachingClient.Cached` and `CachedStale`, which read the forecast cache without a call. `cmd/api/app.go` builds one forecast cache and gives it to both the weather service and the today service.
- **Saved areas:** the `areas.Store` port gains `Get` (one document read, another user's area is not found), with the Firestore adapter and the in-memory fake.
- **API entry point:** `cmd/api/areaglance.go` reads the area, then asks for the weather and the avalanche danger at once and answers both.
- **Web domain:** `app/areas/glance.ts` turns the answer into words (`weatherText`, `dangerLine`) and decides whether to show the daily-limit sentence. No React or network code.
- **Web adapter:** `getAreaGlance` in `lib/medi-api-client.ts` (20-second timeout). The answer is untrusted: every field is checked; a negative amount, a low above the high, an unknown status or an odd shape counts as not loaded, and a level off the scale is no level.
- **Web entry point:** `app/areas/page.tsx` asks for every area's line at once after reading the list. `app/areas/area-glance.tsx` renders each line on the server inside its own Suspense boundary and passes it into the client rows (`area-rows.tsx`), so the browser never calls the API (ADR-0032). The daily-limit sentence has its own boundary and waits for every line, holding up nothing else.
- **Rename and delete** refresh the page, so every row's line is asked for again; each answer then comes from the API's caches (the forecast, small request and avalanche caches, and the location lookup), not from Open-Meteo.
- Tests: `internal/weather/today_test.go`, `internal/avalanche/glance_test.go`, `internal/providers/openmeteo/snowwind_test.go`, `cmd/api/areaglance_test.go`, the areas store tests; `app/areas/glance.test.ts`, `lib/glance-client.test.ts`, and the page tests in `app/areas/page.test.tsx`.
