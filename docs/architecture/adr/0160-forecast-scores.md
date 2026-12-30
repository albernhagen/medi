---
title: Score each model's past water forecasts against the nearest SNOTEL station
status: proposed
date: 2026-12-30
---

# ADR-0160: Score each model's past water forecasts against the nearest SNOTEL station

## Context

MEDI-345 asks for a per-area measure of how close each weather model's water forecast has been, over the last 60 days, for each number of days ahead. Medi keeps no forecasts of its own: answers saved in Firestore live 24 hours. So it needs a source of past forecasts and a source of measured water.

## Decision

- **A new domain package, `apps/api/internal/forecastscore`.** It holds the rules and three ports: `StationFinder` (the nearest station), `MeasuredWater` (the station's daily water) and `ForecastWater` (each model's past daily water). It imports no provider. Its adapters are in `internal/forecastscore/sources`.
- **Measured water is SNOTEL's daily precipitation increment** (AWDB element `PRCP`, inches), at the station `GET /snow/depth` uses: the nearest within 25 miles, found through the snowpack service's cached station list. A missing, negative or above-30-inch reading is left out. A date's increment runs from that midnight to the next, in the station's standard time: at station 713, every day from 10 to 29 December 2026 matched the difference between its hourly `PREC` readings at those two midnights.
- **Past forecasts come from Open-Meteo's Previous Runs API** (`previous-runs-api.open-meteo.com`), hourly `precipitation_previous_day1` to `_day3`, for the forecast's 8 models, at the station's point and elevation, so forecast and measurement are for the same place. Hours are summed into the station's days (its fixed UTC offset); a day with any hour missing has no value.
- **The rules.** The window is the 60 days that end yesterday on the station's calendar. A day counts only with both a reading and a forecast. Per model and days ahead: the ratio of summed forecast water to summed measured water, the Pearson correlation of the daily values, and the days counted. With fewer than 20 days or less than 1 in of measured water, the ratio and correlation are null and the days are still given. A series that does not vary gives a null correlation.
- **One request per station a day, from its own share.** The request spans 62 UTC days and costs 10.6 weighted calls (3 variables × 8 models / 10 × 62 / 14). It spends from a tenth of the API's Open-Meteo daily cap (800 of 8,000), through `openmeteo.BudgetedPreviousRunsClient`. Scores are cached in memory per station and day for 6 hours, so areas near the same station share them.
- **The route is `GET /areas/{id}/forecast-scores`** in the signed-in group. It reads the caller's own area only, like the glance and summary routes. No station in range is a 200 with status `no_station`.

## Consequences

- A model the Previous Runs API doesn't keep comes back with 0 days counted, not an error.
- A restart loses the cached scores; the next request per station costs one more call. Scores are not stored in Firestore.
- SNOTEL dates a day's precipitation increment on its own calendar. If its day and the forecast's day are offset, correlations will be lower than they should be; ratios over 60 days are barely affected.
- The web page built for MEDI-346 expects a different route (`GET /weather/accuracy`, mean errors). It stays switched off; wiring it to this route is a separate ticket.

## Alternatives considered

- **Store each day's forecast in Firestore and score later.** Needs 60 days of collection before the first score and a new data store. The Previous Runs API answers now.
- **Score at the area's point.** The station can be up to 25 miles away and thousands of feet lower; comparing the forecast at the station's point is fairer.
- **Days ahead 1 to 7.** Each extra day adds about 3.5 weighted calls per station; 1 to 3 covers the forecasts people act on.
