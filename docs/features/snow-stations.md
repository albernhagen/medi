# Nearby snow stations and their readings

`GET /snow/stations?latitude=&longitude=` lists up to 3 SNOTEL stations within 15 miles of a point, nearest first, each with its latest readings (MEDI-285). SNOTEL is the USDA network of about 900 automatic snow stations in the mountains of the western US and Alaska. It feeds the station table in the redesign (`docs/product/redesign.md`, "Station table"); the forecast page shows it under "Nearby stations and places" ([feature](nearby-stations-and-places.md)). `GET /snow/depth` is unchanged: it still answers one station's 30 days within 25 miles.

One in, one out: this adds an API endpoint. Nothing is replaced: `GET /snow/depth` answers a chart of one station over 30 days, this one a row per station for one day, and the page uses both: the chart opens from its row.

## Product

- Signed-in callers only, like every route; no token answers 401.
- Latitude and longitude are required, -90 to 90 and -180 to 180. Otherwise 400.
- The stations are the 3 nearest active SNOTEL stations that report snow depth, at most 15 miles away in a straight line. A station whose newest reading is more than 3 days before its today is left out, so the list can be shorter than 3.
- No station within 15 miles, as in the eastern US, answers 200 with `"stations": []`. Near British Columbia the province's stations are listed too: [British Columbia snow stations](bc-snow-stations.md).
- Each station has `id` (such as `713`), `name`, `elevationFeet`, `distanceMiles` (one decimal), `latitude`, `longitude`, `url` (its page on the NRCS site), `date`, `readingAt` (UTC) and `fetchedAt` (UTC), and these values for `date`, in inches unless named:
  - `depthInches`: snow depth (AWDB element `SNWD`).
  - `newSnow24hInches`, `newSnow3dInches`, `newSnow7dInches`: the rise in depth from 1, 3 and 7 days before `date`. A fall in depth (settling or melt) is 0, never below.
  - `waterInches`: snow water equivalent (element `WTEQ`).
  - `airTempF`: the observed air temperature in degrees F (element `TOBS`).
- A value the station did not send is `null`, never 0. A new-snow value is `null` when either day has no depth. Depth and water below 0 are dropped as `null`; temperatures below 0 are kept.
- `date` is the newest day with a depth reading; when no day in range has one, the newest day with any reading. Today is often not reported yet, so `date` is often yesterday.
- `readingAt` is when the readings on `date` were taken (MEDI-756): the midnight that ends `date` in the station's fixed UTC offset, because the source dates a daily value by the day it closes (its `periodRef` parameter defaults to `END`, and Medi doesn't send it). It is `null` when `date` is still the station's today. British Columbia's stations send the hour of the reading `date` comes from.
- `units`: `{snow: "in", temperature: "F", elevation: "ft", distance: "mi"}`. `source`: `{name: "USDA NRCS SNOTEL", url: "https://wcc.sc.egov.usda.gov/"}`. Each station also has `network` (`"SNOTEL"`), and `sources` lists each source asked with its credit and `status` (`ok` or `failed`).

## Answers

| Case                                          | Status | Body                                                                   |
| --------------------------------------------- | ------ | ---------------------------------------------------------------------- |
| Stations in range, or none                    | 200    | The fields above; `stations` may be `[]`                               |
| Out-of-range or missing coordinates           | 400    | `{"error": "..."}`                                                     |
| No token                                      | 401    | `{"error": "sign in first", "code": "unauthenticated"}`                |
| The station list failed, or every station did | 502    | `{"error": "the snow station source failed", "code": "source_failed"}` |

When one or two of the 3 stations fail to answer, the others still come back. Each failed station is left out of `stations` and named in `unavailable` (id, name, elevation, distance and link), so the table can say that a station didn't answer. A station with no recent reading is not in `unavailable`. A failure is retried after 1 minute.

The stations are asked at the same time, so a slow source holds a request for about one call's timeout (15 seconds), not one per station.

The tests use two samples of station 713: `data_red_mountain_measurements.json` has made-up values that cover the edge cases, and `data_red_mountain_live.json` is a real answer recorded on 2026-12-29 that pins the live layout.

## Architecture

- `apps/api/cmd/api/snowstations.go` is the entry point: it parses the query, calls `snowpack.Service.GetNearbyStations` and maps the answer to the response.
- `apps/api/internal/snowpack` (domain, `stations.go`) picks the stations, works out the new snow and drops stale stations. It shares the station list and its cache with `GET /snow/depth`.
- Each station is asked once for 11 days of `SNWD`, `WTEQ` and `TOBS`, ending on its today in the fixed UTC offset the source dates its values in: enough for a 7-day rise from a reading 3 days old.
- **Caching**, in memory per API process, through `internal/ttlcache`: the station list for 24 hours (shared with `GET /snow/depth`), each station's readings for 1 hour, keyed by station and day, at most 1,000 entries. A failure is kept 1 minute. A request makes at most 4 outside calls (the list and 3 stations), and the same point asked again within the hour makes none.
- `apps/api/internal/providers/snotel` (adapter) adds `GetDailyData`: `GET /data?stationTriplets=…&elements=SNWD,WTEQ,TOBS&duration=DAILY&beginDate=…&endDate=…`, with the same timeout, size caps and HTTPS-only redirects as before. It asks only for those 3 elements and refuses any other code without a request.
- Tests: `go test ./internal/snowpack/ ./internal/providers/snotel/ ./cmd/api/`. The sample answers are `apps/api/internal/providers/snotel/testdata/stations_red_mountain.json` and `data_red_mountain_measurements.json`. The build sandbox could not reach the source, so they were written by hand in the live shape: station 713's position and elevation are the live ones, the other stations' positions are approximate and the values are made up. `go test -tags integration ./internal/snowpack/ ./internal/providers/snotel/` makes real calls and logs what it got, to refresh them.
- Decision: [ADR-0077](../architecture/adr/0077-snotel-measured-snow-depth.md) (the SNOTEL source). Security: [snow stations](../security/snow-stations.md).
