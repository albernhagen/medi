---
title: Benchmark scoring reads Rogers Pass snow water from British Columbia's season and archive files
status: proposed
date: 2026-12-31
---

# ADR-0215: Benchmark scoring reads Rogers Pass snow water from British Columbia's season and archive files

## Context

Rogers Pass has no SNOTEL station (the USDA's automatic snow stations), so scoring forecasts there needs water measured by British Columbia's automated snow weather stations (MEDI-366). Medi already reads the province's files through the `bcsnow` adapter ([ADR-0174](0174-bc-snow-stations.md), [ADR-0176](0176-bc-snow-stations-daily-cap-and-daily-water.md), [ADR-0187](0187-bc-snowpack-against-normal.md)). That gives this season's snow water and precipitation, and past seasons' snow water. It does not give past seasons' precipitation, or both values over a range of dates.

The files are under `https://www.env.gov.bc.ca/wsd/data_searches/snow/asws/data/` and need no key. Each has a `DATE(UTC)` column, then one column per station headed `<id> <name>`. Checked live on 2026-12-31:

| File                  | Holds                            | Size on 2026-12-31             | Covers                               |
| --------------------- | -------------------------------- | ------------------------------ | ------------------------------------ |
| `SW.csv`              | This season's snow water, hourly | 792,795 bytes, 2,184 rows      | 2026-10-01 00:00 to now              |
| `PC.csv`              | This season's gauge, hourly      | 1,087,179 bytes, 2,184 rows    | 2026-10-01 00:00 to now              |
| `SW_DailyArchive.csv` | Past snow water, daily           | 5,801,220 bytes, 25,683 rows   | 1967-10-01 to at least 2026-09-30    |
| `PC_Archive.csv`      | Past gauge readings, hourly      | 70,672,571 bytes, 200,958 rows | 2003-10-01 00:00 to 2026-09-30 23:00 |

- The snow water archive has most days at 16:00. Recent days also have an empty 00:00 row.
- No file has a repeated time, or a cell that is not a number for station 2A34P. That station's first value is in October 2021.
- **The gauge does not restart on October 1.** At 2A34P it read 394 mm at 2026-09-30 23:00 and 394 mm at 2026-10-01 00:00. It drops when it is emptied, at any time of year: from 1,025 to 279 mm on 2026-02-05, and from 737 to 94 mm on 2026-05-22.

## Decision

- **Station 2A34P, Glacier NP Rogers Pass Lower.** It is active and reports both values. 2A17P Fidelity Mountain is inactive and is not used.
- **A port in a new domain package.** `internal/benchmark` owns `StationWater`: one entry per UTC day over a range, with snow water and gauge readings in inches, nil when missing. It imports nothing else of Medi's. `internal/snowpack`, which owns the other British Columbia ports, imports the SNOTEL provider.
- **The existing adapter implements it.** `bcsnow.Client.WaterBetween` adds one file, `PC_Archive.csv`, and shares the client's caches, redirect rule and daily cap with every other use.
- **One source per day.** Days from the season file's first row on come from the season files, earlier ones from the archives. The archives are downloaded only when a range starts before the season.
- **A value is a reading, not a gain.** It is the day's last reading. A day the gauge drops has no usable gain; whoever subtracts must leave it out.
- **A missing station is an error.** A file with no column for the station fails with the station's id and the file's name. A blank, non-number or implausible cell is nil.
- **Caps.** `PC_Archive.csv`: 256 MB, 600,000 rows and a 3-minute timeout, since it took 41 seconds to download. The rest keep theirs: 8 MB for `SW.csv` and `PC.csv`, 20 MB for `SW_DailyArchive.csv`, 20 seconds each. A redirect off HTTPS is refused. All calls count toward the cap of 300 a UTC day per process.
- **Caching.** In memory per process: the season files for an hour, the archives for a day. The archive is read as a stream and kept as one 4-byte number per station and day, about 4 MB. When an archive's daily refresh fails, the last good copy is served with a warning in the log and no error, however old it is.
- **Licence.** Open Government Licence - British Columbia. Whatever shows a score from this data credits the "Province of British Columbia, Automated Snow Weather Stations" and says "Contains information licensed under the Open Government Licence - British Columbia."

## Consequences

- Nothing calls `WaterBetween` yet, so no user sees a change and no new download happens until the scoring work uses it.
- The first call for a past season can take from 41 seconds to 3 minutes. It belongs in a job, not behind a page (R-MEDI-366-2 in [the security doc](../../security/bcsnow.md)).
- A past day's snow water is read at about 16:00 UTC and this season's at the day's last hour. The snow water gain from September 30 to October 1 therefore covers about 31 hours, not 24.
- For up to a day after the files start again on October 1, an archive copy fetched before then can lack the season that just ended. Its days are nil until the next refresh.
- Values are rounded to a tenth of an inch (2.5 mm), like Medi's other readings from the hourly files.

## Alternatives considered

- **A second adapter package.** It would download the same files into a second cache and count calls under a second cap.
- **The port in `internal/snowpack`.** No new package, but the domain package would then import a provider.
- **`SWDaily.csv` for this season's snow water.** Smaller, but it has no precipitation, and `SW.csv` is already cached.
- **Treat a stale archive as an error.** A past season's readings rarely change, so an outage would stop scoring for no gain in accuracy.
