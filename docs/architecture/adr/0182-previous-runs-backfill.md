---
title: Backfill each saved point's water forecast history once from Open-Meteo's Previous Runs API
status: proposed
date: 2026-12-30
---

# ADR-0182: Backfill each saved point's water forecast history once from Open-Meteo's Previous Runs API

## Context

The water factors (MEDI-336) learn how far each model's water forecast tends to be off at a place. They need about 60 days of past forecasts. Medi's own daily records ([ADR-0167](0167-daily-forecast-records.md)) started recently, so for weeks there is too little to learn from. Open-Meteo's Previous Runs API keeps what each model forecast for an hour 1 to 7 days before it, and forecast scores already call it ([ADR-0160](0160-forecast-scores.md)). MEDI-356 asks to fetch that history once per saved point, inside the Open-Meteo daily budget ([ADR-0048](0048-open-meteo-cache-and-daily-call-cap.md), [ADR-0115](0115-open-meteo-answers-and-daily-count-in-firestore.md)), from a share that can't stop page forecasts, and never on a page load. It rules out new jobs, schedulers, routes and a higher cap.

## Decision

- **One request per point, about 21 weighted calls.** Days ahead 1 to 6 (`precipitation_previous_day1` to `_day6`) for the forecast's 8 models, over the 62 UTC days that end yesterday: 6 × 8 / 10 × 62 / 14 = 21.3. 62 days cover 60 whole local days in any North American time zone. `GetBackfillRuns` in the Open-Meteo adapter makes it; `BudgetedBackfillRunsClient` spends its cost before the call, by the same rules as the scores' client.
- **In the digest job, after the emails.** A new step, after the measured water step, with its own 45 seconds. The API never builds the backfill client, so a page load can't make a backfill call; a test fails if any file outside the digest command and the backfill's own packages uses it.
- **From the digest's budget, never the API's.** Page forecasts spend from the API's 8,000. The backfill spends from a share of 300 of the digest's 1,500 (`backfillCap`), which leaves 1,200 for the email's forecasts, more than the 900 its 60 points need. The share's count is kept in Firestore (`backfillOpenMeteoCalls/{YYYY-MM-DD}`), as the digest's whole count is, so the morning's runs together stay under 300. Every backfill call is also counted in the digest's total, and Open-Meteo's daily-limit answer stops it like any other call.
- **Once per rounded point.** Points are rounded to 0.01 degrees, as the forecast cache and the forecast records do. A stored `forecastBackfill/{key}` document means the point is done; it is never fetched again. A point that fails (elevation, call or write), or whose answer has no whole day for any model, has no document, so a later run tries it again.
- **Stop and resume.** The first call the share refuses stops the run. Points are tried in key order, and the stored documents mark the finished ones, so the next day's runs go on with the rest.
- **A day's water needs all 24 hours.** Each model's hourly water is summed into UTC days. A day with a missing hour is null, never 0, as in the forecast records.
- **Its own store.** The domain package `internal/digest/backfill` owns the `Runs`, `Elevations` and `Store` ports; `internal/digest/firestorebackfill` is the Firestore adapter. The history is not written into `forecastRecords`, whose records are by local issue date and hold snow too.

## Consequences

- With about 60 saved points, the backfill finishes in about 5 days, about 13 points a day.
- About 300 of Open-Meteo's 10,000 free calls a day go to the backfill until it is done; the API's 8,000 and the digest's 1,500 still add up to 9,500.
- A point saved later is backfilled on the next digest run that has share left.
- A failed call still spends its 21.3 from the share, and a failing point is tried again on every run, with no attempt limit. If more than about 14 points failed every time, they would use the whole share each day and block the points after them. The `failed` count in the run's log line shows this; an attempt limit can be added if it happens.
- MEDI-336 can read `forecastBackfill` as well as `forecastRecords`. The two differ: the backfill's days are UTC days and its leads count from the model run, while the records' days are local and count from Medi's fetch.
- Someone who removes a saved area leaves its backfill document; it holds no user data, only a rounded point and numbers.

## Alternatives considered

- **Days ahead 1 to 3, as the scores ask.** 10.6 calls, but the factors would have nothing for days 4 to 6 of the forecast.
- **A share of the API's budget.** The API's process is the one pages use; spending there risks the page forecasts and puts the call in the page's process.
- **Write into `forecastRecords`.** Its documents are keyed by local issue date and hold snow, which the Previous Runs water alone can't give; mixing the two would also change which record the forecast check keeps.
- **A new Cloud Run job.** Out of scope, and the digest already runs every morning with the needed reads.
