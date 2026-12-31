---
title: Compare raw and adjusted water on the newest 14 days, from stored daily water, with a read-only command
status: proposed
date: 2026-12-30
---

# ADR-0207: Compare raw and adjusted water on the newest 14 days, from stored daily water, with a read-only command

## Context

Medi works out a water factor per saved location and weather model ([ADR-0181](0181-water-factor-per-area-and-model.md)): measured water over forecast water. Raw totals stay the default until there is proof that the adjusted ones are nearer to what falls. A factor always looks good on the days it was fitted to, so the proof has to come from other days (MEDI-359).

The stored factor holds only sums over its whole period. It can't be refitted without some of its days. Three other collections hold water by day: `measuredWater` ([ADR-0148](0148-measured-snotel-water.md)), `forecastRecords` ([ADR-0167](0167-daily-forecast-records.md)) and `forecastBackfill` ([ADR-0182](0182-previous-runs-backfill.md)).

## Decision

- **Hold out the newest 14 days,** ending yesterday in UTC. Fit on the 60 days before them, the span the nightly scores cover. This is how a factor is used: worked out from the past, applied to the days that follow.
- **Fit with the production rules.** `waterfactor.FactorFor` and `forecastscore.ScoreDays` do the work, so the minimum days, the pull toward 1 and the limits are the same. The report never uses a stored factor's value, because the held-out days are in it.
- **Stored factors say which locations and stations to compare.** `waterFactors` is the only stored pairing of a location with a station.
- **Daily water comes from the three collections above.** A day's 1-day-ahead forecast is the daily record's; where there is none, the backfill's.
- **Error is the size of the difference between a forecast total and the measured total** over the held-out days that have both. The smaller error wins the location. For all models together, a location's errors are summed over its models first.
- **Missing is never zero.** A pair with no such day is "no data". A pair whose fit days give no factor is "no factor". Neither counts for a side.
- **All or nothing.** Any failed or unreadable read ends the run with exit code 1 and no report.
- **A command run by hand,** `apps/api/cmd/waterreport`, with a person's Google token as the `invite` command has. It has no Open-Meteo or station client. It stops above 500 locations, the most one night can store, and after 5 minutes.

## Consequences

- The report needs measured water on at least 20 fit days, so it compares nothing until about five weeks after `measuredWater` began.
- The refit is close to the production fit, not equal to it. The nightly scores take past forecasts at the station's point; the stored daily forecasts are at the saved location. The scores read a SNOTEL station's daily precipitation; `measuredWater` keeps the larger of the gauge and snow pillow gains.
- The backfill's days are UTC days and a SNOTEL station's are local, so a storm at the edge of a day can fall on two dates. Over a total this only matters at the two ends of the period.
- The nightly scores pair a location with a station up to 25 miles away; `measuredWater` covers stations within 15 miles and 1,500 ft of it. A location whose station is outside that shows "no data".
- 14 days is one or two storms. One run is weak evidence; runs a few weeks apart, over many locations, say more.
- Rejected: repeating the fit with each block of days left out in turn (more days to compare, but it fits on days after the ones it judges); holding out random days (a storm would land on both sides); fetching the past days again from Open-Meteo and the stations (the ticket rules out outside calls); storing daily scores (a new data store for a report run a few times).
