# Forecast models

Medi asks Open-Meteo for five weather models at every point: `gem_seamless` (GEM), `ecmwf_ifs` (ECMWF), `gfs_seamless` (GFS), `ncep_nbm_conus` (NBM) and `ecmwf_aifs025_single` (AIFS). Until MEDI-74 it also asked for `gfs_graphcast025` (GraphCast) and `ncep_nam_conus` (NAM); both had stopped sending values, so they were dropped and nothing replaced them.

## Product

- The forecast page and `GET /weather/forecast` show the models that sent values for the point. A model that doesn't cover the point has no line or key entry; at White Pass, BC, that is NBM, so the page shows four models.
- Where Canada's 2.5 km HRDPS model covers the point, GEM's first 40 hours or so come from it: Open-Meteo's `gem_seamless` uses HRDPS first, then blends into the longer GEM models. The page's sources section says so when GEM is shown. HRDPS is not asked for as a model of its own, because it would repeat GEM.
- Values stay in inches, °F and mph for Canadian points too.

## Coverage checked on 2026-12-26

Hours with a temperature, out of 240 requested:

| Model                           | Rogers Pass | Whistler | Banff | White Pass, BC (59.71, -135.05) | Grand Mesa  |
| ------------------------------- | ----------- | -------- | ----- | ------------------------------- | ----------- |
| gem_seamless                    | 229         | 229      | 229   | 229                             | 229         |
| ecmwf_ifs                       | 240         | 240      | 240   | 240                             | 240         |
| gfs_seamless                    | 240         | 240      | 240   | 240                             | 240         |
| ecmwf_aifs025_single (no gusts) | 240         | 240      | 240   | 240                             | 240         |
| ncep_nbm_conus                  | 240         | 240      | 240   | not covered                     | 240         |
| ncep_nam_conus (dropped)        | not covered | 0        | 0     | not covered                     | 0           |
| gfs_graphcast025 (dropped)      | 0           | 0        | 0     | 0                               | 0           |
| gem_hrdps_continental           | 43          | 43       | 43    | 43                              | not covered |

- NAM's last run in Open-Meteo's metadata is 2026-11-03 06:00 UTC. GraphCast's is 2026-05-05 00:00 UTC, with no values in the last 60 days.
- `gem_seamless` equals `gem_hrdps_continental` for the first 40 hours at the four Canadian points (temperature, snowfall and gusts). HRDPS also covers the northern US (Snoqualmie, Glacier, the Tetons, Mount Washington) but not Grand Mesa, Berthoud Pass or Salt Lake.
- When several models are asked for, Open-Meteo leaves an uncovered model's fields out and still answers 200, so Medi doesn't choose models by location.

## Cost

One forecast request asks for 25 variables per model over 16 days. With five models it costs 25 weighted calls (25 x 5 / 10, times 2 two-week blocks), down from 35 with seven ([call budget](open-meteo-call-budget.md)).

## Noticing the next dead model

After each answer from Open-Meteo (not each cache hit), the API checks which requested models sent no value at all in any hourly or daily column. It logs one warning naming them (`open-meteo sent no values for some requested models`, field `models`). NBM missing is normal outside its area and is logged at info level instead.

## How it works

- `apps/api/internal/providers/openmeteo/client.go`: `modelVars`, the one model list. `ForecastRequestCost` counts it.
- `apps/api/internal/providers/openmeteo/model_values.go`: `modelsWithoutValues` and the log lines, called from `Client.GetForecast`.
- `apps/api/internal/weather/models.go` (`AllModels`) and `columns.go`: the same five models, their names and their columns.
- Recorded test data from before MEDI-74 still holds GraphCast and NAM columns; they are ignored when read.
- Tests: `openmeteo/model_values_test.go` (the five models asked for, the log lines), `openmeteo/budget_test.go` (the cost), `weather/ensemble_budget_test.go` (the ensemble gets half the daily budget), `weather/service_partial_day_test.go` (the recorded sample maps the five models), `cmd/api/weather_test.go` (a point with no NBM) and `apps/web/app/forecast/page.test.tsx` (no NBM on the page, the HRDPS sentence).
