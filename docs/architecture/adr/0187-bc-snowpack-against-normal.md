---
title: British Columbia snowpack against normal, with the normal worked out from the province's daily record
status: proposed
date: 2026-12-30
---

# ADR-0187: British Columbia snowpack against normal, with the normal worked out from the province's daily record

## Context

`GET /snow/season` (MEDI-473, [ADR-0171](0171-snowpack-against-normal.md)) compares this winter's snow water with normal at the nearest SNOTEL station. SNOTEL stops at the border. Andy wants it to work for Canadian places too (MEDI-474). British Columbia publishes no daily normal as data, but it publishes every station's daily snow water: `SWDaily.csv` (this season, 47 KB, updated each morning) and `SW_DailyArchive.csv` (every past day since 1967, 5.8 MB, refreshed about weekly), under the Open Government Licence - British Columbia. Its own summary uses "Percent of Period-of-Record Median", and many stations are too young for a 1991 to 2020 normal.

## Decision

- **The domain works the normal out.** A new port, `snowpack.WaterRecordNetwork`, gives the station list and one station's whole daily water record in inches. `NewBCNormals` implements the existing `NormalsSource` port over it: a date's normal is the median of every past season's value on that calendar day (February 29 uses February 28), only with at least 10 years, and it says how many years. The usual peak is the median of each past season's highest value (seasons with at least 200 values, at least 10 of them) on the median day those peaks fall. The season history's normal uses every past season for these stations, not 1991 to 2020.
- **The `bcsnow` adapter reads the two files** as streams (1 MB and 20 MB caps), joins them by station id and calendar date, and keeps them as compact numbers per station (a float32 a day), never text. The daily file is fetched at most once an hour, the archive at most once a day, one fetch at a time each; when an archive refresh fails, the last good one is served and the retry backs off. The same client instance serves the stations route and forecast scores, so its daily cap of 300 calls covers these too.
- **One station rule across both networks.** The season service merges SNOTEL's station list with British Columbia's (only for a point in the box around the province) and takes the nearest within 50 miles with recent water and a normal. The 5-station limit counts SNOTEL calls only; a BC station costs no call of its own.
- **A failed network leaves the other to answer.** When a network fails (its station list, a station or its files), no further station of that network is asked and the other's still are. This changes ADR-0171's "a failed station stops the search" to "stops that network's search". With no station found, a failure still answers 502, never "no station".
- **The answer says what the normal is and credits the source.** The summary carries its normal (`kind`, `period`, `years`) and source; the route's `source` gains `attribution`, empty for SNOTEL and the licence's statement for British Columbia.
- **Percents use the source's precision.** Percent of normal and of peak are worked out before the inches are rounded to a tenth for display, so 202 mm against 249 mm is 81%, as the province says, not 82%.

## Consequences

- A cold archive costs one 5.8 MB download (about 4 seconds) inside the first request near British Columbia each day per process.
- The archive in memory is at most about 12 MB for today's 135 stations over 59 years.
- Near the border, a SNOTEL outage is answered from a British Columbia station and the other way round, so the page and the Areas table can briefly name different stations while one network is down.
- Normals differ by a point or two from the province's published table on some weeks (checked for 7 stations over 7 weeks); the method is the same.
