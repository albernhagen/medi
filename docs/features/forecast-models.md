# Forecast models

Medi compares eight weather models at every point, in this order: `ncep_nbm_conus` (NBM), `ecmwf_ifs` (ECMWF), `ecmwf_aifs025_single` (AIFS, ECMWF's AI model), `gfs_seamless` (GFS), `ncep_aigfs025` (AIGFS, NOAA's AI model), `gem_seamless` (GEM), `icon_seamless` (ICON) and `ncep_rrfs_conus` (RRFS). MEDI-275 added AIGFS, ICON and RRFS and moved the point's single-value fields to a second, smaller request (ADR-0123).

## Product

- The forecast page and `GET /weather/forecast` show the models that sent values for the point. A model that doesn't cover the point has no line or key entry; at White Pass, BC, that is NBM and RRFS.
- Each model has a `kind`: `blend` (NBM), `conventional` (ECMWF, GFS, GEM, ICON, RRFS) or `ai` (AIFS, AIGFS).
- Each model has an `inConsensus` flag. It is false only for AIGFS: against 28 SNOTEL stations in November and December 2026 it gave 33% to 250% of the measured water by site, the least consistent of the eight. AIGFS keeps its own table row, but never moves a low, middle or high across models: the page's shading, middle line, headline and average row, and the snow ratio's median temperature, use only models in consensus.
- Since MEDI-294 every model has its own line and a chip in the model key ([model key](model-key.md)); AIGFS still never counts towards the shading.
- Where Canada's 2.5 km HRDPS model covers the point, GEM's first 40 hours or so come from it: Open-Meteo's `gem_seamless` uses HRDPS first, then blends into the longer GEM models. The page's sources section says so when GEM is shown.
- Values stay in inches, °F and mph for Canadian points too.
- The Areas page's glance reads the same eight-model forecast as the page. The small five-model snow and wind request it once made is gone (MEDI-293).

## Coverage checked on 2026-12-29

Hours with a temperature at Red Mountain Pass, out of 336 requested: NBM 270, ECMWF, AIFS, GFS and AIGFS 336, GEM 246, ICON 174, RRFS 90. AIFS and AIGFS send no gusts. Only GFS, ICON and RRFS send a freezing level. RRFS sends nothing at Rogers Pass, BC. A missing gust, freezing level or hour is left out, never 0.

## Cut, and why

- HRRR: already GFS's first two days (`gfs_seamless`). NAM is retired and GraphCast sends nothing.
- UKMO: 6 days, no freezing level or snow depth. JMA, CMA and Météo-France: coarse or short.
- `showers`, every daily variable except sunrise and sunset, and per-model copies of fields that only need one value. 14 days instead of 16.

## Cost

Three requests per point, from the same cache, saved answers and daily budget ([call budget](open-meteo-call-budget.md)):

- Request 1, every model: 10 hourly variables, 8 models, 14 days, 8.0 weighted calls (10 x 8 / 10).
- Request 2, the point's conditions: no `models` parameter, 9 hourly and 2 daily variables, 14 days, 1.1 weighted calls.

- Request 3, the air above the point: temperature and wind speed at six pressure levels (925 to 650 hPa) from `gfs_global`, 14 days, 1.2 weighted calls. Only the snow ratio uses it ([ADR-0274](../architecture/adr/0274-fitted-fallback-snow-ratio.md)).

Together 10.3, down from 14.29 for the old single request (25 variables, 5 models, 16 days).

## Noticing the next dead model

After each answer from Open-Meteo (not each cache hit), the API checks which requested models sent no value at all. It logs one warning naming them (`open-meteo sent no values for some requested models`, field `models`). NBM and RRFS missing is normal outside their areas and is logged at info level instead.

## How it works

- `apps/api/internal/providers/openmeteo/upper_air.go`: request 3, `UpperAirRequestCost` and its decoder.
- `apps/api/internal/providers/openmeteo/client.go`: `modelVars` and `hourlyVars` (request 1), `conditionsHourlyVars` and `conditionsDailyVars` (request 2), `snowWindModelVars` (the dashboard). `ForecastRequestCost` and `ConditionsRequestCost` count them.
- `apps/api/internal/providers/openmeteo/cache.go`: `CachingClient.GetForecast` makes request 1, then request 2, and adds the second to a copy of the first. Then it makes request 3 (`upper_air.go`) the same way. When only request 2 or 3 fails, the forecast is returned without it. An upper-air answer with a variable that has no value at all logs one warning.
- `apps/api/internal/weather/models.go` (`AllModels`: name, kind, consensus, own snowfall) and `columns.go`: the eight models and their columns.
- Recorded test data (`weather/testdata/openmeteo_forecast_response.json`) was extended by hand: AIGFS from GFS with no gusts or freezing level, ICON from GEM for 174 hours, RRFS from NBM for 90 hours, then null.
- Tests: `openmeteo/models_test.go` (the exact requests and costs), `openmeteo/conditions_test.go` (both requests, request 2 failing), `openmeteo/upper_air_test.go` (request 3, its cost, cache and failures), `openmeteo/model_values_test.go` (the log lines), `weather/service_partial_day_test.go` (the water split and the recorded sample), `cmd/api/weather_test.go` (kinds, consensus, conditions, sunrise) and `apps/web/app/forecast/forecast.test.ts` (consensus on the page).
