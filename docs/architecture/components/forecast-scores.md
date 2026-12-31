# Forecast scores and water factors

How Medi keeps past forecasts and measured water, and compares them.

## Scores

`GET /areas/{id}/forecast-scores` scores each model's water forecasts made 1 to 3 days ahead against the nearest station's measured daily water over the last 60 days, through the `internal/forecastscore` domain package. Its adapters (`internal/forecastscore/sources`) find the station through the snowpack service, read SNOTEL's daily precipitation, and read past forecasts from Open-Meteo's Previous Runs API in one request per station a day, from a tenth of the daily budget ([ADR-0160](../adr/0160-forecast-scores.md), [feature](../../features/forecast-scores.md)).

Where no SNOTEL station is in range of a point near British Columbia, they use the nearest British Columbia station and its daily water through the same `bcsnow` client instance as `GET /snow/stations`, and the answer names the network and carries the province's licence; the forecast page says an Alberta point is not covered ([ADR-0178](../adr/0178-bc-stations-in-forecast-scores-and-measured-water.md), [feature](../../features/bc-forecast-scores.md)).

`GET /forecast-scores/benchmark` scores the fixed benchmark sites (`forecastscore.BenchmarkSites`, the same points as the nightly job's) through a second `forecastscore.Service` on the same station finder and Previous Runs share, whose `sources.GainsWater` adapter applies the nightly job's larger-of-two gauge and pillow rule to SNOTEL's `WTEQ` and `PREC` as well as to British Columbia's stations; the web app's `/benchmark` page lists every site by model and days ahead ([ADR-0186](../adr/0186-benchmark-site-scores.md), [feature](../../features/benchmark-scores.md)).

For later benchmark scoring over past seasons, the `internal/benchmark` domain package also owns the `StationWater` port, daily snow water and gauge readings for one station over a date range; the `bcsnow` client implements it from the province's season and archive files, for station 2A34P at Rogers Pass, and nothing calls it yet ([ADR-0215](../adr/0215-bc-automated-snow-weather-stations.md)).

## Measured water and past forecasts

The `digest` command also records measured water: after the emails, once a day, the `internal/measuredwater` domain package matches each saved area to the nearest SNOTEL station within 15 miles and 1,500 ft (elevation from the location service), fetches daily WTEQ and PREC through the same `snotel` adapter in batched calls (at most 10 a run by default), and stores each station and date's gauge gain, pillow gain and measured water in Firestore `measuredWater` through `internal/measuredwater/firestorewater` ([ADR-0148](../adr/0148-measured-snotel-water.md), [feature](../../features/measured-water.md)). It also records the nearest British Columbia station to each area near the province and to fixed benchmark sites (Rogers Pass), through its `BCProvider` port and the digest's own `bcsnow` client ([ADR-0178](../adr/0178-bc-stations-in-forecast-scores-and-measured-water.md)).

After that, the `internal/digest/backfill` domain package fetches each saved point's past water forecasts once (days ahead 1 to 6, 62 days) from Open-Meteo's Previous Runs API, from a share of 300 of the digest's daily budget counted in `backfillOpenMeteoCalls`, and stores them in `forecastBackfill` through `internal/digest/firestorebackfill`; the API never makes this call ([ADR-0182](../adr/0182-previous-runs-backfill.md), [feature](../../features/score-backfill.md)).

## Daily forecast records

`apps/api/cmd/forecastcheck` keeps a daily record of what each weather model forecast, for scoring forecasts later; nobody sees it yet. The `internal/forecastcheck` domain package reads every user's saved points (`internal/areas/firestoreareas`), rounds them as the forecast cache does, takes the newest saved Open-Meteo answer for each (`internal/providers/openmeteo/firestoreanswers`), and stores each model's daily water and snow by days ahead, and its wind, temperature, rain and freezing level for the issue date ([ADR-0247](../adr/0247-weather-in-daily-forecast-records.md)), in `forecastRecords` through `internal/forecastcheck/firestorerecords`. It never calls Open-Meteo. In prod it is the Cloud Run job `medi-forecast-check`, started at 07:50 Denver time, after the digest's last run ([ADR-0167](../adr/0167-daily-forecast-records.md), [feature](../../features/forecast-records.md)).

## Benchmark site forecasts

`apps/api/cmd/benchmark` keeps what every model and ensemble forecast for the places listed in `config.yaml`, 0 to 14 days ahead, once a day and for good. The `internal/benchmark` domain package decides which sites still need today's record; its adapters fetch from Open-Meteo through the shared saved answers (`sources`) and store in `forecastRecords` (`firestorebenchmark`). Its calls count in `benchmarkOpenMeteoCalls`, at most 450 weighted calls a UTC day. In prod it is the Cloud Run job `medi-benchmark`, started at 08:20 Denver time ([ADR-0237](../adr/0237-benchmark-site-forecasts.md), [ADR-0279](../adr/0279-benchmark-cloud-run-job.md), [feature](../../features/benchmark-sites.md)).

## Water factor

The `internal/waterfactor` domain package works out a water factor per saved point and model from the nightly forecast scores: measured water over 1-day-ahead forecast water, pulled toward 1 when little water was measured and limited to 0.8 to 2.0. Its `Scores` port gives the scores, and an empty list removes no factors; its `Store` port, implemented by `internal/waterfactor/firestorefactors`, keeps them in Firestore `waterFactors` and replaces or removes every point's document in one commit. Nothing calls it until the nightly scores job lands (MEDI-336), and nothing applies the factor yet ([ADR-0209](../adr/0209-water-factor-empty-scores-list.md), [ADR-0208](../adr/0208-water-factor-stale-station-guard.md), [feature](../../features/water-factor.md)).

`apps/api/cmd/waterreport`, run by hand, prints whether adjusted water is nearer than raw to what the stations measured. `CompareHeldOut` in `internal/waterfactor` refits each factor without the newest 14 days and compares both totals on those days. It reads the locations from `waterFactors` and the daily water from `measuredWater`, `forecastRecords` and `forecastBackfill`, writes nothing and calls nothing but Firestore ([ADR-0207](../adr/0207-held-out-report-for-the-water-factor.md), [feature](../../features/water-factor-report.md)).
