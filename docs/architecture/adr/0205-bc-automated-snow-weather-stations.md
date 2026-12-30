---
title: Benchmark scoring reads British Columbia's past snow water and precipitation through bcsnow
status: proposed
date: 2026-12-30
---

# ADR-0205: Benchmark scoring reads British Columbia's past snow water and precipitation through bcsnow

## Context

Rogers Pass has no SNOTEL station (the US network of automatic snow stations), so scoring forecasts there over past seasons needs measured water from British Columbia (MEDI-366). The station is 2A34P, Glacier NP Rogers Pass Lower, which reports snow water (a pillow) and precipitation (a gauge). Fidelity Mountain, 2A17P, is inactive and not used.

`internal/providers/bcsnow` already reads the province's files ([ADR-0174](0174-bc-snow-stations.md), [ADR-0176](0176-bc-snow-stations-daily-cap-and-daily-water.md), [ADR-0187](0187-bc-snowpack-against-normal.md)). Three things were missing: past seasons' precipitation, one call for a date range that can cross October 1 (when the province starts new files), and an error for a station a file doesn't have. `DailyWater` returns no days for one.

## Decision

- **Extend `bcsnow`, don't add a second adapter.** ADR-0176 gives the reason: a second one would download the same files twice under a second cap.
- **The port belongs to a new domain package.** `internal/benchmark` owns `StationHistory`, with one call, `WaterBetween(stationID, from, to)`. It has its own day type because `internal/snowpack` imports the SNOTEL provider, and this package may import none.
- **One file per day and value.** This season's hourly file answers from the first day it has. The archive answers only for earlier days, and is downloaded only when the range starts before that day. So a day in both files comes back once, and always from the same file.
- **Missing is nil.** A blank, non-number or implausible value, or a day with no row, is nil, never 0. A file with no column for the station is an error that names the station and the file.
- **Values are readings, not gains,** in inches to a tenth, as `DailyWater` gives them. The gauge is cumulative from October 1. The scoring rule ([ADR-0178](0178-bc-stations-in-forecast-scores-and-measured-water.md)) works out each day's gain.

| File (under `https://www.env.gov.bc.ca/wsd/data_searches/snow/asws/data/`) | Used for                                             | Size cap | Timeout    | Cached |
| -------------------------------------------------------------------------- | ---------------------------------------------------- | -------- | ---------- | ------ |
| `SW.csv`                                                                   | This season's snow water, last reading of a UTC day  | 8 MB     | 20 seconds | 1 hour |
| `PC.csv`                                                                   | This season's precipitation, last reading of the day | 8 MB     | 20 seconds | 1 hour |
| `SW_DailyArchive.csv`                                                      | Past snow water, one reading a day at 16:00 UTC      | 20 MB    | 20 seconds | 1 day  |
| `PC_Archive.csv` (new)                                                     | Past precipitation, last reading of the day          | 256 MB   | 3 minutes  | 1 day  |

All four share the client's cap of 300 calls a UTC day and its retry back-off. A redirect off HTTPS is refused. No key is needed.

**Licence:** Open Government Licence - British Columbia. Anything that shows these values must credit "Contains information licensed under the Open Government Licence - British Columbia."

## Not checked yet

The build sandbox can't reach the province's site. `PC_Archive.csv`'s name, that it is hourly, and its size are therefore assumptions, not observations. The 256 MB cap and 3 minutes assume about 25 years of hourly rows of about 600 bytes (about 130 MB) at the 1.5 MB a second the snow water archive came at. The test samples are written by hand in the live shape of the files already in use. If the name is wrong, a range that needs the archive fails with the source's status; it never returns missing values as if they were real. Run `go test -tags integration -run WaterBetween_Integration ./internal/providers/bcsnow` with network before anything depends on past seasons (R-MEDI-366).

## Consequences

- Nothing calls the port yet, so no download is added to any request today. The first caller should run in a job: a cold archive read may take minutes.
- The precipitation archive is read as a stream and kept as 4 bytes a station a day, a few MB in memory.
- On archive days the pillow is read at 16:00 UTC and the gauge at the end of the UTC day, so their daily gains cover periods up to 8 hours apart. The first day of a season's gains spans two files and the gauge's reset.
- The province refreshes the archives about weekly, so in early October the last days of September can be nil until it does.
- When an archive refresh fails after an earlier success, the last good copy is served, as ADR-0187 decided.

## Alternatives considered

- **Add the call to `snowpack.HourlyNetwork`.** Its fakes and callers would all change for a call only benchmark scoring needs.
- **Return an unknown station as no days.** A renamed column would look like a season with no measurements.
- **Fill this season's blank days from the archive.** A day's value would then depend on whether the range reached the archive.
