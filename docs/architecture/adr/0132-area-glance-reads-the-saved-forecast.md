---
title: The area glance reads the saved full forecast, never the small snow and wind request
status: proposed; its high and low, and the peak gust on the glance route, superseded by ADR-0249; its one forecast call became two with ADR-0278 (the air aloft)
date: 2026-12-29
---

# ADR-0132: The area glance reads the saved full forecast, never the small snow and wind request

Supersedes [ADR-0072](0072-area-glance-small-open-meteo-request.md): its small Open-Meteo request. The route, the area read, the avalanche part and the per-row streaming stay as ADR-0072 decided.

## Context

The Areas page's comparison table and the daily email's overview table need more from each area's glance (MEDI-293, `docs/product/redesign.md`, "Areas page"): snow ranges for the next 24 hours, 3 days and 7 days with the count of models, the peak gust with its direction, today's high and low, danger by band for today and tomorrow, the problems, and the nearest SNOTEL station.

ADR-0072's small request asked for 4 variables, 5 models and 2 days. It can't give 7 days of snow, the wind direction or the temperature, and widening it would make it a second full forecast under a different request key, so it could never reuse what the forecast page and the digest already save.

Since [ADR-0115](0115-open-meteo-answers-and-daily-count-in-firestore.md), every full forecast is saved in Firestore for 3 hours and shared by the API and the digest. A saved area's point is usually there already: the digest fetches it each morning, and the forecast page whenever someone opens it.

## Decision

- **Source.** The glance's weather comes from the point's full forecast, under the same request key as the forecast page: first the page's forecast cache in memory; else the glance's own caching client, which reads memory, then the saved answers in Firestore, and only then calls Open-Meteo; else, when that fails, the page's cached forecast up to 12 hours old.
- **No conditions call.** The glance's caching client wraps the Open-Meteo client in a type that offers only the forecast call, so it never asks for the point's conditions (the second request the page makes).
- **Cap.** A call the glance makes spends from its own share of the daily budget, `weather.GlanceCapShare`: a quarter of `MEDI_OPENMETEO_DAILYCAP` (2,000 of 8,000). Past it the weather part answers `daily_limit`, as before, and the avalanche danger still shows. The quarter is counted in memory by each API instance, so with several instances running the glance could spend that quarter once per instance. The whole cap is still one shared count in Firestore, so the total never passes `MEDI_OPENMETEO_DAILYCAP`; only the split between the glance and the page loosens. `today_budget_test.go` checks that the service is built on the share and that a used-up share refuses a glance without a call while the page can still spend.
- **Windows.** The 24-hour, 3-day and 7-day windows start at the current hour in the area's time zone. A model counts in a window only when it has snowfall for every hour of it; the range is the lowest and highest of those models' totals, with their count. The peak gust is the middle of the highest gusts of the models with a gust every hour of the next 24, and its direction is the mean of their directions at those peaks. The high and low are the middle of the models' values for today, leaving out a model whose day is partial. Only models in consensus count (AIGFS is out, [ADR-0123](0123-eight-forecast-models-in-two-open-meteo-requests.md)). Snowfall is the snow from water at the hour's ratio ([ADR-0109](0109-snow-depth-from-model-water-and-snow-ratio.md)).
- **Avalanche.** The glance adds each band's level for today and tomorrow, the center's ID as its short name, and today's problem names. A band without a rating is null, never a level.
- **Station.** The nearest SNOTEL station with a recent reading comes from the snowpack service behind `GET /snow/stations` (MEDI-285), with its own 1-hour cache. None in range, or SNOTEL failing, is null.
- **Never chances.** The glance never asks the ensemble: chances cost about five times a forecast.
- **Shape.** Every new field is added beside the old ones, so the existing rows keep working. A value that can't be worked out is null, never 0.

## Consequences

- An area whose forecast is saved costs no Open-Meteo call, only one Firestore read when the API's memory doesn't have it.
- An area whose forecast isn't saved costs a full forecast (about 9 weighted calls for 16 days) instead of 2. The page then reuses it at no cost. The glance's quarter of the cap is about 220 such forecasts a day, about 27 different points refreshed every 3 hours around the clock.
- The glance keeps a second memory cache of up to 20 full forecasts, about the size of the page's.
- The small request's code (`Client.GetSnowWind`, `SnowWindCachingClient`, their tests and the `snowwind` cache kind) is deleted with this change: it had no caller left. `apps/api/CLAUDE.md` still names it in one line; only Andy merges that file, so that line is corrected apart from this change.
- Each glance also asks the snowpack service. Its station list and readings are cached, so a page of 25 areas asks NRCS at most once an hour per nearby station.

## Alternatives considered

- **Widen the small request to 7 days with wind direction and temperature.** Cheaper per call than the full forecast, but a different key: it would never reuse the forecast the page and the digest save, so most glances would pay for it.
- **Read only saved forecasts and never call.** No spend at all, but an area nobody opened and the digest skipped would show nothing until tomorrow.
- **Spend from the shared budget with no share.** Simpler, but 25 areas a user could take the forecast page's calls.
