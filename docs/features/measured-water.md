# Measured SNOTEL water

Each morning, after the digest emails go out, the `digest` command records the water measured on recent days at the SNOTEL station near each saved area (MEDI-344, [ADR-0148](../architecture/adr/0148-measured-snotel-water.md)). Nothing shows it yet: it is the data a later ticket will score forecasts against. British Columbia's stations and the Rogers Pass benchmark site are recorded the same way ([BC forecast scores](bc-forecast-scores.md)).

These are daily gains, for scoring. The next step of the same command saves something else: the water standing in the snow at Alberta's stations, in its own collection, `stationSnowWater`, for the season chart (MEDI-496, [snowpack against normal](snowpack-normals.md)). Neither step reads the other's data, and Alberta's stations are not in `measuredWater`.

## Product

No user-visible change. Medi now keeps, for each SNOTEL station near a saved area, how much water fell each day, so forecasts can later be checked against what was measured.

## How it works

- **Which station.** For each saved area of every invited person, the nearest active SNOTEL station within 15 miles and within 1,500 ft of the area's elevation. The elevation comes from the same lookup the forecast uses (USGS, then Open-Meteo). An area with no such station is logged and gets none.
- **Which days.** The 7 days ending yesterday on the station's calendar. Each run rewrites the days that have a reading, so a late reading is picked up. A day with no reading is not written, so an outage at the station never replaces an earlier reading with a missing one.
- **The water for a day.** The gauge gain (PREC on the date minus PREC the day before) and the pillow gain (WTEQ on the date minus WTEQ the day before). The water is the larger, floored at 0. With one gain it is that gain, floored at 0. With neither it is missing (null), never 0.
- **Where it goes.** Firestore `measuredWater/{triplet}_{date}`, such as `713:CO:SNTL_2026-12-29`, with `triplet`, `date`, `wteqGainIn`, `precGainIn`, `waterIn` and `recordedAt`.
- **How often.** Once a day: a complete run writes `measuredWaterRuns/{date}` and later digest runs that day skip the step. A run that hit the cap, skipped a station, left areas without a lookup, or could not read one person's account or areas is not complete, and the next digest run tries again.

## Limits

- At most `-awdb-cap` AWDB calls a run (default 10, 1 to 50), the station list included; stations are asked for in batches of up to 25. At the cap the run logs the stations left and stops calling, with no error.
- The step has 45 seconds. Finding the areas' elevations may use 20 of them; when that time is up, the areas left wait for the next run and the stations matched so far are still fetched and stored. A failed or oversized call skips its stations; the emails and the exit code are never affected.

## Running it

It runs inside the digest: `go run ./cmd/digest -project demo-medi` on the emulators (see `apps/api/CLAUDE.md`). The log line `measured water: recorded` gives the counts. Pass `-awdb-cap 2` to try the cap.
