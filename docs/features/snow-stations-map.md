# Snow stations for the Maps tab

`GET /snow/stations/map?latitude=&longitude=` answers every snow station around a point, for a map (MEDI-810). The [station table's route](snow-stations.md), `GET /snow/stations`, stops at 3 stations within 15 miles, which leaves a map nearly empty. The area page's [Maps view](area-maps.md) shows them.

One in, one out: this adds an API endpoint and replaces nothing. The table's route answers a different question and keeps its 3.

## Product

- Signed-in callers only; no token answers 401. A missing or out-of-range latitude or longitude answers 400.
- Every active station that reports snow within 50 miles in a straight line, nearest first, at most 60: SNOTEL and, near British Columbia, the province's [stations](bc-snow-stations.md). No station in range answers 200 with `"stations": []`.
- Each station has `id`, `network` (`"SNOTEL"` or `"BC snow station"`), `name`, `latitude`, `longitude`, `elevationFeet`, `distanceMiles`, `depthInches`, `newSnow24hInches`, `waterInches`, `date` and `url`.
- A value the source did not send is `null`, never 0, elevation included.
- The table's rules decide which reading is shown and when a station is stale: a SNOTEL station with no reading in the last 3 days, or a British Columbia station with none in the last 48 hours, is left out.
- `units` is `{snow: "in", elevation: "ft", distance: "mi"}`. `sources` lists each source asked, SNOTEL first, with `network`, `name`, `url`, `attribution` and `status` (`ok` or `failed`). Show British Columbia's `attribution`, the licence statement, wherever its stations are shown.
- When one source fails, the other's stations still come back and the failed one says `failed`. The answer is 502 `source_failed` only when no station comes back and either SNOTEL's station list failed or the readings of every station in range failed.

```json
{
  "stations": [
    {
      "id": "713",
      "network": "SNOTEL",
      "name": "Red Mountain Pass",
      "latitude": 37.89168,
      "longitude": -107.71389,
      "elevationFeet": 11060,
      "distanceMiles": 0.5,
      "depthInches": 48,
      "newSnow24hInches": 4,
      "waterInches": 12.4,
      "date": "2026-12-26",
      "url": "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713"
    }
  ],
  "units": { "snow": "in", "elevation": "ft", "distance": "mi" },
  "sources": [
    {
      "network": "SNOTEL",
      "name": "USDA NRCS SNOTEL",
      "url": "https://wcc.sc.egov.usda.gov/",
      "attribution": "",
      "status": "ok"
    }
  ]
}
```

## Architecture

- `apps/api/cmd/api/snowstationsmap.go` parses the query, calls `snowpack.Service.GetMapStations` and maps the answer.
- `apps/api/internal/snowpack/mapstations.go` (domain) picks the stations and applies the rules above.
- **One SNOTEL request** for all stations: `GetDailyDataForMap` in `apps/api/internal/providers/snotel` asks `GET /data` for up to 60 stations' `SNWD` and `WTEQ` over 5 days. The nearest 60 SNOTEL stations are asked, so a stale one among them is not replaced by the 61st.
- **Caching**, in memory per API process: the readings answer for 1 hour, shared by every point with the same stations in range, at most 200 answers; a failure for 1 minute. The station lists are the ones already cached for 24 hours. British Columbia's readings are the hourly files the table already uses.
- **Cap:** one API process makes at most 1,000 of these requests in a UTC day (`snowpack.MaxMapCallsPerDay`). After that SNOTEL is `failed` on the map until the next day; the table and the chart are not affected.
- Tests: `internal/snowpack/mapstations_test.go`, `internal/providers/snotel/batch_test.go`, `cmd/api/snowstationsmap_test.go`, and `cmd/mockproviders/services_test.go` against the made-up data. The batched request has not been tried against the live service for 60 stations, because the build sandbox can't reach it.
- Security: [snow stations](../security/snow-stations.md).
