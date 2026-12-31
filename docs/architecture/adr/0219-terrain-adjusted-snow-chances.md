---
title: Adjust each ensemble member's water by its parent model's station factor, and return adjusted day chances beside the raw ones
status: proposed; its raw hourly snow and water bands superseded by ADR-0266; the factor multiplies anchored members, not raw ones, since ADR-0330
date: 2026-12-31
---

# ADR-0219: Adjust each ensemble member's water by its parent model's station factor, and return adjusted day chances beside the raw ones

## Context

The chance of 6 or 12 inches of snow counts ensemble members. Members carry as little mountain water as the models they are runs of, so those chances read low. The forecast already multiplies each model's water by a factor from a stored station fit ([ADR-0183](0183-adjusted-water-in-the-forecast-answer.md), the `StationFits` port). The ensembles had no such step (MEDI-339).

## Decision

- **The same port and limits as the forecast.** The probability service reads `StationFits` once per answer. A factor is used only above 0 and at most 10. No new store, and no Open-Meteo or station call.
- **A fixed parent model per ensemble:** GFS ensemble from GFS, ECMWF ensemble from ECMWF IFS, GEM ensemble from GEM, ECMWF AI ensemble from AIFS, GFS AI ensemble from AIGFS.
- **Scale water first.** Each member's precipitation and snowfall are multiplied by the factor before the snow ratio, day totals, percentiles and chances. The domain works out the raw and the adjusted numbers from the same members.
- **Raw stays the default.** `daily[].snow` and `daily[].snowfall` keep their meaning. `daily[].adjustedSnow` and `daily[].adjustedSnowfall` are added, with `adjustment` (status, reason, station, fit window) and each ensemble's `adjustmentFactor`. An ensemble with no factor counts raw, so with no factor at all the adjusted numbers equal the raw ones.
- **Day values only.** Hourly percentiles (the chance bands) and gusts are not adjusted.
- **The page** shows adjusted rows under the raw ones, labelled and explained, only when at least one factor changes them.

## Consequences

- The answer grows by three chances and one range per ensemble and day.
- Until a fit store adapter replaces `weather.NoStationFits`, every answer says `no_fit` and the page looks as before.
- The factor is fitted on the deterministic model, not on its ensemble. An ensemble runs on a coarser grid, so its shortfall may be larger than its parent's.
- Rejected: scaling the chances or percentiles after they are worked out (a chance can't be scaled, and only the members give the right one); replacing the raw values (users could not compare); adjusted hourly bands (nothing shows them, and they would add two more hourly series per ensemble to each answer).
