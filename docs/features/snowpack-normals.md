# Snowpack against normal

`GET /snow/season?latitude=&longitude=` says how this winter's snowpack compares with a normal one at the nearest SNOTEL station: "124% of normal", the usual peak, and the season's history for a chart (MEDI-473). Snowpack here is snow water equivalent (the water held in the snow, AWDB element `WTEQ`, inches), never depth: SNOTEL publishes no normal for depth. The web pages that show it come in later tickets. One in, one out: nothing is replaced; it adds one route on the existing SNOTEL adapter, with no new outside service.

## Product

- Signed-in callers only, like every route; no token answers 401. Latitude and longitude are required, -90 to 90 and -180 to 180; otherwise 400.
- **Which station.** The nearest SNOTEL station within 50 miles that has a water reading from the last 3 days (on the station's calendar) and a normal for that day. At most 5 stations are asked, nearest first. 50 miles, not the depth route's 25, because percent of normal is a regional figure; the distance and elevation always come back so the reader can judge. If a station's call fails, the answer is 502 rather than a further station, so the forecast page and the Areas table always name the same station.
- `station`: `id`, `name`, `network` (`SNOTEL`), `elevationFeet`, `distanceMiles` (one decimal) and `url`, the station's page on the NRCS site.
- `summary`: `date` (the newest of the last 3 days with both water and a normal), `waterInches`, `normalInches`, `percentOfNormal`, `percentReason`, `usualPeak` (`{waterInches, month, day}`, or `null`) and `percentOfPeak`.
- **How percent of normal is worked out.** The normal for a date is the median of that date's water across the seasons ending 1991 through 2020, as SNOTEL publishes it. Percent of normal is water now divided by that normal, times 100, rounded to a whole number: 11.8 in against a normal of 9.5 in is 124. When the normal is under 1.0 inch the percent is `null` and `percentReason` is `too_early`, because a small normal gives silly percentages in October and in summer; otherwise `percentReason` is `null`. Percent of peak is water now over the station's median peak, rounded the same way: 11.8 in of a 25.0 in usual peak is 47. It is `null` when the station has no usual peak.
- `normal`: `{kind: "median", period: "1991-2020", years: null}`. A later source sends its own period and years.
- `season` (the year the season ends in; a season runs October 1 to September 30) and `seasonLabel` (such as `2026-27`).
- `days`: one entry per calendar day from October 1 to September 30, each `{date, waterInches, normalInches, p10Inches, p90Inches, lowestInches, highestInches}`. `waterInches` is this season's, `null` for days not measured yet. The others come from the station's past seasons, this one left out: the normal (median of the seasons ending 1991 to 2020), the 10th and 90th percentiles and the lowest and highest. Each needs at least 10 seasons with a value on that day, or it is `null`. February 29 uses February 28's figures. A missing value is always `null`, never 0; a measured 0 stays 0.
- `pastSeasons`: the 10 newest complete past seasons, plus the seasons with the highest and the lowest peak on record, newest first, each once. Each is `{season, label, start, waterInches, peakInches, peakDate, recent, highestPeak, lowestPeak}`; `waterInches` has one value per day from `start` (October 1) to September 30, `null` when missing. A season with under 200 daily values is left out. "On record" means since October 1979, the first day asked for.
- `units`: `{water: "in", elevation: "ft", distance: "mi"}`. `source`: `{name: "USDA NRCS SNOTEL", url: "https://wcc.sc.egov.usda.gov/"}`. `fetchedAt`: when the season's record came from the source, in UTC.

## Answers

| Case                                                      | Status | Body                                                             |
| --------------------------------------------------------- | ------ | ---------------------------------------------------------------- |
| A station in range with a recent reading and a normal     | 200    | The fields above                                                 |
| Out-of-range or missing coordinates                       | 400    | `{"error": "..."}`                                               |
| No token                                                  | 401    | `{"error": "sign in first", "code": "unauthenticated"}`          |
| No station within 50 miles, or none of the 5 qualifies    | 404    | `{"error": "...", "code": "no_station"}`                         |
| The source failed (station list, a station or the record) | 502    | `{"error": "the SNOTEL source failed", "code": "source_failed"}` |

Checked against the live source on 2026-12-30: station 713, Red Mountain Pass, had 11.8 in on December 29 against a median of 9.5 in (124%), and a median peak of 25.0 in on April 25 (47%). Its whole water record answered in about 1 second with 1.05 MB.

## Architecture

- `apps/api/cmd/api/snowseason.go` is the entry point: it parses the query, calls `snowpack.SeasonService.GetSnowSeason` and maps the answer.
- `apps/api/internal/snowpack` (domain): `normals.go` holds the station rule, the summary and the caching; `season.go` works out the days and past seasons from the record. The service owns the `NormalsSource` port (recent water with normals, and the whole record) and reads the station list through the `StationLister` port, which the depth service implements, so the cached list is shared.
- `GetSnowpackSummary` is a cheaper call on the same service for callers that need only the numbers, such as the Areas table: it makes only the small recent-water call and never asks for the full record.
- `snotelnormals.go` is the SNOTEL adapter behind `NormalsSource`. It calls two `snotel.Client` methods: `GetDailyDataWithNormals` (`GET /data?...&elements=WTEQ&duration=DAILY&centralTendencyType=ALL`, 1 MB cap) and `GetDailyRecord` (from 1979-10-01 to the station's today, 4 MB cap; the other calls keep their caps). A missing `median`, `average` or peak is `null`, never 0.
- **Caching**, in memory per API process, through `internal/ttlcache`: each station's summary for 1 hour (keyed by station and day, at most 1,000), each station's computed season history for 6 hours (at most 100; the raw body is not kept), failures for 1 minute. The station list is the depth route's, cached 24 hours.
- Tests: `go test ./internal/snowpack/ ./internal/providers/snotel/ ./cmd/api/`. The live answer above is the fixture `internal/providers/snotel/testdata/data_red_mountain_normals.json`; the multi-year record is made up in the tests in the same shape.
- Decision: [ADR-0171](../architecture/adr/0171-snowpack-against-normal.md). Security: [snowpack normals](../security/snowpack-normals.md).
