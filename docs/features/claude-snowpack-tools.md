# Claude's snowpack tools

Claude can answer "percent of normal for these ten passes" in one call, for places in the US and Canada, show a season against normal, list the snow stations round a place (MEDI-833), and give an estimate of the snow where no station is near (MEDI-837). The four tools are on Medi's [MCP endpoint](mcp-connection.md), the address Claude connects to. They use the same sources and numbers as the site and never call Open-Meteo. Security: [claude-snowpack-tools.md](../security/claude-snowpack-tools.md).

One in, one out: nothing goes. The tools answer from services the site already has, and Claude had no snow data before.

## Product

A missing value is always `null`, never 0. The unit is in each field's name. `name` is optional, cut to 100 characters, and comes back as `place`; without one, `place` is the coordinates.

### `get_snowpack`

Takes `places`, 1 to 10 of `{name, latitude, longitude}`. It answers with one entry a place, in the same order, and each source's credit once.

- **The station** is the one `GET /snow/season` picks ([the rule](snowpack-normals.md)), with its network, elevation and distance.
- **The water:** `waterInches`, `normalInches`, `percentOfNormal`, `usualPeak` and `percentOfUsualPeak`, all for `readingDate`, the station's day.
- **The reading time:** `readingAt` is the midnight that ends that day at a SNOTEL station. It is `null` for British Columbia, whose daily file gives only the day, and for Alberta, where Medi keeps the day's last reading without its time.
- **The depth** is the same station's latest, with its own day and time. Alberta's stations have none, because Medi reads only their water. A British Columbia depth that is less than its water is left out, and `depthReason` says so ([the rule](bc-snow-stations.md)).
- **A missing number has its reason in words** next to it: `percentOfNormalReason`, `percentOfUsualPeakReason` and `depthReason`. For example, the normal is under 1 inch, or no station is in range.
- **`status`** is `ok`, `no_station` or `failed`. A place that failed doesn't hold back the others. A place that isn't in after 25 seconds is `failed`, and asking again usually works because its answer is kept once it arrives.

### `get_snow_season`

Takes one place, and optionally `from` and `to`. It answers with the same water figures as above and the season's days: this season's water, the normal, and the 10th and 90th percentiles, lowest and highest of past seasons.

- **Weekly** without a range: every seventh day from October 1, plus the newest reading. These are single days, not weekly averages.
- **Daily** with `from` and `to`, both in this season (October 1 to September 30).
- **Past seasons** are the ones the [season chart](season-snowpack-chart.md) can show. `waterInches` has one value for each entry of `days`, on the same calendar day. February 29 is `null` in a season without one.
- **The values are the chart's.** On the summary's day they are the summary's, as on the chart.

### `list_snow_stations`

Takes one place and `maxMiles`, up to 50 and 50 when left out. It lists the stations of the forecast page's [station table](snow-stations.md) and the [Maps tab](snow-stations-map.md), nearest first, each once. The table's stations (the nearest 3, within 15 miles) also have new snow over 3 and 7 days and air temperature. As on the site, Alberta's stations are not listed.

`unavailable` names stations whose readings could not be fetched. A source marked `failed` means some of its stations or readings are missing this time.

### `get_estimated_snow`

Takes `places` as `get_snowpack` does. For each it gives the snow depth and the water in it from NOAA's daily analysis, the numbers of [`GET /snow/map/point`](snow-map.md), with the time each is for. It is an estimate for a cell of about 1 km, not a reading, and the description tells Claude to say so.

- **`status`** is `ok`, `no_data` or `failed`. `no_data` is a place outside the lower 48 states and southern Canada, or at sea. 0 means no snow.
- **`reason`** says in words why a number is `null`. When the day's calls to NOAA are used up, it says that they start again at 00:00 UTC.

### Long answers

An answer is at most 60,000 characters of JSON. `leftOut` says in words what is missing.

- A season loses its past seasons' daily water, oldest first. Their peaks stay. Every day of a whole season is at most about 53,000 characters without them.
- A station list loses its furthest stations. 60 stations are about 23,000 characters, so this is only a guard.
- 10 places of `get_snowpack` are under 15,000 characters, and of `get_estimated_snow` under 8,000, so neither can reach the limit.

## Architecture

- `apps/api/cmd/api/mcptools_snowpack.go` adds the tools, reads their input, writes the reasons and shortens long answers. A lookup of `get_snowpack` runs on its own goroutine, where a panic would stop the API, so `snowToolBefore` catches it.
- `mcptools_snowmap.go` has `get_estimated_snow`, over the snow map's service and its memory.
- `internal/snowpack/seasonrows.go` picks the weekly or daily days and lines the past seasons up by calendar date, as the web's `seasonChart` does.
- `internal/snowpack/stationsaround.go` joins the station table's and the map's stations, and has `GetStationReadings`, the latest readings of one station. The depth comes from it, so it is always the depth at the station the percent is from.
- Caches and daily caps are the services' own: nothing is asked twice for Claude and the site.
- Tests: `cmd/api/mcptools_snowpack_test.go` calls the tools through `/mcp` and compares British Columbia's and Alberta's stations with `GET /snow/season`'s. `mcptools_snowmap_test.go` compares `get_estimated_snow` with its route. The rules are tested in `seasonrows_test.go` and `stationsaround_test.go`.
