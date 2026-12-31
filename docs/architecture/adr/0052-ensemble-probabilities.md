---
title: Ensemble probabilities total each member first, weight each model equally and share the Open-Meteo daily cap
status: proposed; its request, 7 days, three models, wind speed and cost superseded by ADR-0130, its 23 or 25 hours on a clock change by ADR-0249; its members used as sent amended by ADR-0330 (anchored to their parent model, the raw ones beside them)
date: 2026-12-25
---

# ADR-0052: Ensemble probabilities total each member first, weight each model equally and share the Open-Meteo daily cap

## Context

A single model run gives one answer. An ensemble runs the same model many times with small changes, so the spread of its members shows how likely an outcome is. MEDI-89 adds `GET /weather/probabilities` on Open-Meteo's ensemble host (`https://ensemble-api.open-meteo.com/v1/ensemble`, no key) for the three ensembles Andy asked for at minimum (`docs/product/research.md`): GFS (31 columns with the control run), ECMWF (51) and GEM (21).

Three choices shape every number the route returns:

- **Order of work.** The median of a 3-day total is not the sum of three daily medians. Adding up hourly percentiles gives totals no member forecast.
- **Mixing models.** Pooling every member would let ECMWF's 51 members outvote GEM's 21.
- **Budget.** The ensemble draws on the same free-tier limit of 10,000 calls a day as the forecast ([ADR-0048](0048-open-meteo-cache-and-daily-call-cap.md)). Open-Meteo does not say how ensemble members count.

## Decision

- **Request.** Hourly `snowfall`, `precipitation`, `wind_speed_10m` and `wind_gusts_10m` for 7 days, models `gfs025,ecmwf_ifs025,gem_global`, in inches and mph, in the point's time zone. Columns are read by key pattern (`<variable>_<model key>` for the control run, `<variable>_memberNN_<model key>` for members), not one struct field each.
- **Totals inside each member first.** For each member, the running snow and precipitation totals from the first hour, the day's snow total and the day's highest gust are worked out first. Percentiles and chances are taken across members after that. Percentiles of hourly values are never added up.
- **Missing values.** A null stops a member's running total: every later hour of that member has no total. A member counts toward a day only if it has a value for every hour of it, and only if the response has every hour of that local day (23 or 25 on a clock change). A model with no values for a variable is left out of it, never counted as 0 ([ADR-0044](0044-missing-model-values-are-left-out.md)). GEM sent gusts as all null on 2026-12-25, so gust numbers use GFS and ECMWF.
- **Percentiles.** The 10th, 25th, 50th, 75th and 90th, per hour, for running snow total, running precipitation total, wind and gust. Each value sits at the middle of its weight on a 0 to 1 scale, and percentiles between two values are interpolated. With equal weights this is the `(k - 0.5) / n` plotting position.
- **Chances.** Per local day, the share of members whose day snow total is at least 1, 6 and 12 inches, and whose highest gust is at least 30 and 50 mph. A threshold counts when it is reached (`>=`).
- **Equal weight per model.** In the combined numbers each model with values carries the same total weight, split evenly over its members. A combined chance is the mean of the models' chances; a combined percentile weights each member `1 / members of its model`. Every number returns the count of members behind it.
- **One cache and one cap.** The forecast's caching client is now a shared core used by both `openmeteo.CachingClient` and `openmeteo.EnsembleCachingClient`: same 1-hour reuse, same rounded point, one call for requests that arrive together, same pauses after a failure, same 6-hour stale answer. The app builds one `openmeteo.DailyBudget` and hands it to both, so a call to either host spends from the same cap, and the ensemble host is not called once the cap is reached.
- **The forecast keeps half the cap.** The ensemble client gets a share of the budget (`DailyBudget.Share`): at most half the daily cap, 4,000 weighted calls by default. Probabilities can run out for the day, but they can't stop `GET /weather/forecast`. The forecast may still use the whole cap when nobody asks for probabilities.
- **Cost, erring high.** Each ensemble member column counts as its own model: `RequestCost(4 variables, 103 columns, 7 days) = ceil(41.2) = 42` weighted calls a request.

## Consequences

- A first look at a point now costs up to 77 weighted calls (35 forecast, 42 ensemble). The ensemble share allows 95 new points a day, and that leaves the forecast calls for at least 114. Refresh the cost from a measured request once Open-Meteo's counting of members is known.
- Equal weighting makes the combined numbers less smooth than pooling: GEM's 21 members carry as much weight as ECMWF's 51.
- Ensemble data is coarse (about 25 km, 3-hourly upstream). Nothing corrects ensemble bias.
- Checked against the live host for Grand Mesa on 2026-12-25: every column had a value for every hour, with no nulls between the 3-hourly steps, except GEM's gusts, which were null throughout. The fixture is a trimmed real answer; `TestCaptureSnapshots/openmeteo_ensemble` refreshes it.
- The cache pauses after a minute or hour 429 are kept per host, not shared; only the daily limit is shared, through the budget.
