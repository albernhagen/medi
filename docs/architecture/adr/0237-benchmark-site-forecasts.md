---
title: Record the benchmark sites' forecasts and ensembles once a day, for good
status: proposed; ADR-0278 adds one call a site for the air aloft, so 4 sites count 284, not 276
date: 2026-12-31
---

# ADR-0237: Record the benchmark sites' forecasts and ensembles once a day, for good

## Context

Andy wants a fixed set of places whose forecasts are kept for good, so models can be scored over whole seasons (MEDI-367). The daily forecast records ([ADR-0167](0167-daily-forecast-records.md)) cover saved areas only, from answers other parts of Medi happened to save. They stop at 13 days ahead and hold no snow ratio and no ensembles.

The ticket asks to write to the scoring store of MEDI-336 (nightly scoring of saved forecasts). That ticket is not merged, and the repo has no such store. The store that exists for scoring forecasts later, and never expires, is `forecastRecords`.

## Decision

- **A new command, `apps/api/cmd/benchmark`,** over the domain package `internal/benchmark`. Its ports are `Forecasts` (one site's forecasts, adapter `sources`) and `Store` (adapter `firestorebenchmark`). The package still imports none of Medi's packages (ADR-0215), so its adapters turn weather types into its own.
- **`config.yaml` lists the sites,** each with a point, an elevation, a time zone and its stations. At most 6, so that one run always fits the daily cap.
- **Records go into `forecastRecords`,** as `benchmark_{site}_{date}`. Saved areas' record IDs start with a number, so neither job can replace the other's record. `waterIn` and `snowIn` have the same shape. No `expiresAt` is written, and the collection has no expiry policy.
- **Ensembles sit in the same `models` field** as the forecast models, under their own IDs. That field is already left out of Firestore's indexes in Terraform, so no infrastructure change is needed. A field of its own would add thousands of index entries a record.
- **One forecast call and one ensemble call per site,** both for 15 days, to reach 14 days ahead. The pages' two ensemble requests ([ADR-0130](0130-five-ensembles-in-two-requests-for-14-days.md)) would be cheaper (48.4 against 59.5 weighted calls) but are two fetches. The conditions call is left out.
- **Saved answers are shared as in [ADR-0115](0115-open-meteo-answers-and-daily-count-in-firestore.md).** A saved answer under 3 hours old (6 for the ensemble) and from the same local day is used instead of a call. The key includes the number of days, so the pages' 14-day answers are not reused; they have no day 14.
- **Its own daily total,** `benchmarkOpenMeteoCalls/{date}`, capped at 450 weighted calls. A run of 4 sites counts 276. With the API's 8,000 and the digest's 1,500 that is 9,950 of the free tier's 10,000. When the total can't be read or written, no call is made. The first refused call fills the total to the cap, so nothing smaller slips through later that day.
- **A site is recorded once a day.** With today's complete record in place, a run fetches and writes nothing for the site. A record that lacks any of the five ensembles keeps those that arrived, is marked `complete: false`, and has no `All` (the ensembles combined), which would mix fewer ensembles than on other days. A later run that day tries again. It replaces the record with a complete one, or a record with no ensemble by one with some.

## Consequences

- About 30 KB a site and day: 4 sites make about 45 MB a year.
- One new data store, the daily total. It replaces nothing: the API's and the digest's totals have their own caps, and sharing one would let the benchmark stop a page's forecast.
- 50 weighted calls a day are left under the free tier with all three caps used up. Another job that calls Open-Meteo must take its calls from one of them.
- A 15-day answer is saved under the site's point, so `forecastcheck` may use it for a saved area at the same rounded point. It is a normal forecast, and that record then reaches day 14.
- When MEDI-336 lands, it can read these records from `forecastRecords`. If it brings its own store, the records have to be copied or its reader pointed here.
- Nothing runs the command in prod yet. It needs a Cloud Run job, a schedule and a failure alert in Terraform.

## Alternatives considered

- **A collection of its own.** It would need its own index exemption in Terraform, and the scores would read two stores with the same shape.
- **Adding the sites to `forecastcheck`.** That job must never call Open-Meteo.
- **Replacing the day's record on every run.** An evening rerun would swap the morning's forecast for a later one and make days ahead mean different things on different days.
