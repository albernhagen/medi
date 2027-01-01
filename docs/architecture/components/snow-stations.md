# Snow stations

Measured snow from the USDA, British Columbia and Alberta, in `internal/snowpack`.

## Snow depth

`GET /snow/depth` returns the last 30 days of snow depth measured at the nearest SNOTEL station (the USDA's automatic snow stations in the western US and Alaska) within 25 miles, through the `internal/snowpack` domain package and its `internal/providers/snotel` adapter for the NRCS AWDB REST API. It caches the station list for 24 hours and each station's days for an hour ([ADR-0077](../adr/0077-snotel-measured-snow-depth.md), [feature](../../features/snow-depth.md)). `/forecast` calls it when a reader opens a station's row in its station table, for a 30-day chart ([feature](../../features/measured-snow-depth.md)).

## Nearby stations

`GET /snow/stations` is a second call on the same service and adapter: up to 3 stations within 15 miles, nearest first, each with its latest depth, new snow over 24 hours, 3 days and 7 days, water content and air temperature from one AWDB data call per station. It shares the cached station list and caches each station's readings for an hour ([feature](../../features/snow-stations.md)); `/forecast` shows them in its "Nearby stations and places" section ([feature](../../features/nearby-stations-and-places.md)).

For a point near British Columbia it also lists the province's Automated Snow Weather Stations, through the `HourlyNetwork` port and its `internal/providers/bcsnow` adapter, which reads the province's station map once a day and four hourly CSV files at most once an hour each, under a cap of 300 calls a UTC day, and also gives each station's daily snow water and precipitation for later forecast scoring ([ADR-0176](../adr/0176-bc-snow-stations-daily-cap-and-daily-water.md)); each source fails on its own and is credited in the answer ([ADR-0174](../adr/0174-bc-snow-stations.md), [feature](../../features/bc-snow-stations.md)).

## Snowpack against normal

`GET /snow/season` compares this winter's snow water with normal: a season service in `internal/snowpack` picks the nearest station within 50 miles with recent water and a normal (at most 5 asked), reads the source's normal and usual peak, and works out the season's normal, percentiles and past seasons from the station's whole record.

The source sits behind the `NormalsSource` port, with the SNOTEL adapter over two more `snotel` client calls; it reuses the depth service's station list, caches summaries for an hour and computed histories for 6 hours, and offers a summary-only call that never fetches the record ([ADR-0171](../adr/0171-snowpack-against-normal.md), [feature](../../features/snowpack-normals.md)). For a US or Canadian point, `/forecast` calls it once the forecast is in and streams a percent of normal line near the top and a season chart ([feature](../../features/season-snowpack-chart.md)).

Near British Columbia it also weighs the province's stations in the same nearest-first rule, through a second adapter, `NewRecordNormals`, over the `WaterRecordNetwork` port that the same `bcsnow` client instance implements with two more files (this season's daily snow water, hourly, and the archive since 1967, daily); the domain works out each BC station's normal as the median of all its past years for the date, with at least 10, and a failed network leaves the other to answer ([ADR-0187](../adr/0187-bc-snowpack-against-normal.md)).

Near Alberta it also weighs the province's 16 snow pillows, through a third adapter, `internal/providers/absnow`, on the same port and the same normals code: it embeds the stations and their past years (CanSWE, 1984 to 2025) and fetches each station's last 5 days from `rivers.alberta.ca`, at most 5 stations an answer, each once an hour, under a cap of 600 calls a day ([ADR-0188](../adr/0188-alberta-snowpack-against-normal.md)).

Alberta keeps only those 5 days, so the `digest` command saves every Alberta station's days after the emails (`SaveRecentWater` in `internal/snowpack`, one call a station, at most 20 a run) in Firestore `stationSnowWater` through `internal/snowpack/firestorestationwater`, and the season service fills the season from them ([ADR-0204](../adr/0204-save-alberta-snow-water-each-day.md)).

The Areas page's glance can't wait for a cold start, so `SummaryKeeper` in `internal/snowpack` saves each point's last summary in Firestore `snowpackSummaries`, through `internal/snowpack/firestoresummary`, and answers with it when the live one is late or its source failed ([ADR-0311](../adr/0311-save-the-last-snowpack-summary.md)).

## Station history by day

`HistoryService` in `internal/snowpack` returns a station's depth, new snow, snow water and low and high temperature for each day of a range of up to 366 days. It picks the nearest station within 25 miles with readings, SNOTEL's, British Columbia's and Alberta's together, and lists the values a source doesn't publish. It calls SNOTEL through the `HistoryProvider` port and British Columbia through `DailySeasonNetwork`, which the same `bcsnow` client implements, and reads Alberta's published and saved days. Each station's days stay in memory, so only days not held are asked for. No route calls it yet ([ADR-0272](../adr/0272-station-history-by-day.md), [feature](../../features/station-history.md)).

## Claude's tools

Three tools on Claude's endpoint, `/mcp`, read the services above: percent of normal for up to 10 places, one season, and the stations round a place. A fourth gives NOAA's estimate at up to 10 places from the [snow map's](../../features/snow-map.md) service. They add no source, cache or stored data ([feature](../../features/claude-snowpack-tools.md)).
