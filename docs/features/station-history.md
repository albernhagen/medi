# Station history by day

`snowpack.HistoryService` answers what the snow station near a point measured each day of a date range (MEDI-682). It is the data behind the History view planned in MEDI-673. [`GET /history`](area-history.md) uses it; no page does yet, so nobody sees a change.

One in, one out: this adds no screen, link, setting, data store or endpoint, and replaces nothing. The 30-day depth chart ([measured snow depth](measured-snow-depth.md)) stays until the History view exists.

## Product

- **Asked for** with a latitude, a longitude and two dates, both included, at most 366 days: a week, a month or a season.
- **Each day** has these values. A value with no reading is missing, never 0; a measured 0 stays 0.
  - Snow depth: the day's last reading, in inches. For British Columbia it is missing when that reading is less than the water in the snow of that hour ([a failing sensor](bc-snow-stations.md)). An earlier reading of the day does not replace it.
  - New snow: the rise in depth from the day before, never below 0. Missing when either day's depth is.
  - Snow water (the water held in the snow): the day's last reading, in inches.
  - Low and high temperature, in °F.
- **Which station.** The nearest within 25 miles that has a depth or water reading in the range, among the 3 nearest of SNOTEL's (the USDA's stations), British Columbia's and Alberta's together. If none has, the nearest, with every such value missing. The answer names the station and gives its distance, elevation and source credit.
- **When a source fails,** no further station of that network is asked, so a passing failure doesn't swap in a further station. The other networks' stations still answer. With none left, the answer is an error, not "no station".
- **What each source has:**

| Source           | Depth, new snow, temperatures | Snow water                                       |
| ---------------- | ----------------------------- | ------------------------------------------------ |
| SNOTEL           | The station's whole record    | The station's whole record                       |
| British Columbia | This season, from October 1   | Since 1967 at the oldest                         |
| Alberta          | Not read                      | Past years to July 2025, and the days Medi saved |

- **Unavailable values are named.** For each value a source doesn't publish, the answer lists the days of the range it is missing for, such as depth from September 1 to September 30 in British Columbia. The list ends today: later days are in the answer with every value missing, and are never listed. Anything else missing had no reading, or, for Alberta's snow water after July 2025, was never saved.
- **A station the province's depth file leaves out,** such as Mount Revelstoke (2A06P), has depth and new snow listed as unavailable for the whole range: the province's file has no depth for this station. Its snow water and temperatures still come back (read from the live files on 2027-01-01).
- Days run midnight to midnight in the station's fixed time zone (UTC-8 in British Columbia, UTC-7 in Alberta). A British Columbia low and high need at least 18 hourly temperatures that day. Its snow water before this season is the province's daily value, read around 16:00 UTC.
- Today is often not reported yet, so its values are often missing.

## Architecture

- `apps/api/internal/snowpack/history.go` (domain) owns the service, the ports `HistoryProvider` (SNOTEL) and `DailySeasonNetwork` (British Columbia), and every rule above. Alberta comes through the existing `WaterRecordNetwork` and `StationWaterStore`.
- `apps/api/internal/providers/snotel` asks for `SNWD`, `WTEQ`, `TMAX` and `TMIN` in one request. `apps/api/internal/providers/bcsnow` (`DailySeason`) cuts `SD.csv`, `SW.csv` and `TA.csv`, already downloaded for the station list, into days. The province's snow water archive is read only when a day of the range is before this season.
- **Cache:** each station's days are kept in memory for 30 days, and only the days not held are asked for. Today, a day that ended under 6 hours ago, and a day under 3 days old with a value missing are asked for again after 3 hours. A failure is kept 1 minute.
- **Caps:** 3 stations an answer, 500 SNOTEL calls a UTC day per process, and the British Columbia and Alberta adapters' own caps.
- Tests: `history_test.go` in both packages. The SNOTEL sample `data_red_mountain_history.json` has depth and water recorded on 2026-12-29 and made-up temperatures. The British Columbia season is generated in the live files' shape. `go test -tags integration -run HistoryService ./internal/snowpack` checks a week against the real SNOTEL API.
- Decision: [ADR-0272](../architecture/adr/0272-station-history-by-day.md). Security: [station history](../security/station-history.md).
