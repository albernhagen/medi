---
title: Snowpack against normal behind a normals port, with the season history worked out from the station's record
status: proposed; its "a failed station stops the search" amended by ADR-0187 (it stops only that network's search)
date: 2026-12-30
---

# ADR-0171: Snowpack against normal behind a normals port, with the season history worked out from the station's record

## Context

Andy wants to see how this winter's snowpack compares with a normal one for a place: "124% of normal", the usual peak, and the classic season chart, on the forecast page and in the Areas table (MEDI-473). Snowpack here is snow water equivalent (the water held in the snow), because SNOTEL publishes no normal for depth. SNOTEL's AWDB API sends each day's 1991 to 2020 median and the station's median peak when asked (`centralTendencyType=ALL`). A season chart also needs percentiles and past seasons, which the API does not send. British Columbia's stations come in a later ticket and must fit the same shape.

## Decision

- **A new port, `snowpack.NormalsSource`,** with two calls in domain types: `RecentWater` (the last few days' water with each day's normal, and the usual peak) and `WaterRecord` (every daily value the station has). The SNOTEL adapter, `NewSNOTELNormals`, sits in `internal/snowpack` beside the existing SNOTEL mapping and calls two new `snotel.Client` methods. A British Columbia adapter can come behind the same port.
- **A new service, `snowpack.SeasonService`,** separate from the depth service, so the depth route's callers and fakes keep their interface. It reads the cached station list through a small `StationLister` port, which the depth service now implements, so the list is still fetched once a day.
- **One rule picks the station for every caller:** the nearest within 50 miles with water from the last 3 days and a normal for that day, asking at most 5. A station whose call fails stops the search with 502, so a passing failure never swaps in a further station and the page and the table can't disagree.
- **The summary uses the source's own normal and peak.** The season history works out its normal, percentiles and lowest and highest itself, from the station's whole record (one call from 1979-10-01, up to 4 MB). Its normal is the median of the seasons ending 1991 through 2020, the same definition as the source's; a check on December 29 at station 713 gave the same 9.5 inches.
- **Caching keeps computed answers only:** each station's summary 1 hour, each station's season history 6 hours with at most 100 in memory, failures 1 minute. The raw record body is dropped once worked out.

## Consequences

- The cheap summary call, for the Areas table, never downloads a full record.
- The history's normal for a day can differ by a tenth of an inch from the source's (rounding, or a value the source corrected). The summary's number is the source's.
- A history call is one large request per station every 6 hours per instance. A sweep across many points is bounded by the per-user rate limit and the 100-entry cache, not by a daily cap.
- Records before 1979-10-01 are not read, so "highest and lowest on record" means since then.
