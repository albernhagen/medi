# British Columbia snow stations

`GET /snow/stations` also lists British Columbia's Automated Snow Weather Stations for a point near the province (MEDI-354). SNOTEL stops at the border, so a Canadian point used to get an empty list. The web needs no change: the stations come back in the same shape as SNOTEL ones.

One in, one out: this adds a data source, not a screen, link, setting, store or endpoint. Nothing is replaced: SNOTEL still covers the US.

Data: Province of British Columbia, Automated Snow Weather Stations, [dataset](https://open.canada.ca/data/en/dataset/3a34bdd1-61b2-4687-8b55-c5db5e13ff50). Contains information licensed under the Open Government Licence - British Columbia.

## Product

- For a point inside a box around British Columbia (latitude 47.9 to 60.5, longitude -139.6 to -113.5), the 3 nearest stations within 15 miles come from both networks together, nearest first. Elsewhere the answer is SNOTEL only, as before.
- A British Columbia station has the same fields as a SNOTEL one. `network` is `"BC snow station"` (SNOTEL stations now carry `"SNOTEL"`). `id` is the province's station id, such as `2B08P`; `url` is the dataset page, as the province has no page per station; elevation is converted from metres.
- Only stations the province marks Active are used.
- Each value is the station's newest non-empty reading within the last 48 hours: depth, snow water and air temperature, converted to inches and °F. A value with no reading in that time is `null`, never 0. A station with no reading of any kind in 48 hours is left out.
- `newSnow24hInches`, `newSnow3dInches` and `newSnow7dInches` are the rise in depth from 24, 72 and 168 hours before the newest depth (a reading up to an hour older counts), never below 0; `null` when either depth is missing. The source has no new-snow field.
- `date` is the day of the newest depth reading, or else the newest reading, in UTC-8 (Pacific Standard Time).
- `fetchedAt` is when the oldest of the files behind the readings was fetched.
- `sources` lists each source asked, SNOTEL first: `network`, `name`, `url`, `attribution` and `status` (`ok` or `failed`). For British Columbia, `name` is "Province of British Columbia, Automated Snow Weather Stations" and `attribution` is the licence statement above; show both wherever its stations are shown. The older `source` field still names SNOTEL.
- When British Columbia's source fails, any SNOTEL stations still come back and its entry in `sources` is `failed`. Its stations in range, when the list loaded but the readings did not, are named in `unavailable`. The same holds the other way round when SNOTEL's list fails. With no station at all, the answer is 502 `source_failed` only when SNOTEL's list failed or every station in range failed. British Columbia's list failing alone gives an empty answer with that source `failed`, so a US point inside the British Columbia search box still gets a 200. British Columbia's 3 nearest stations are picked after those with no reading in 48 hours are left out. The Areas page glance shows only the nearest SNOTEL station, never a British Columbia one, because it labels the station SNOTEL and has no place for the licence credit.

## Architecture

- `apps/api/internal/providers/bcsnow` (adapter) fetches the station list (GeoJSON from `openmaps.gov.bc.ca`) at most once a day and each of `SW.csv`, `SD.csv`, `PC.csv` and `TA.csv` (from `www.env.gov.bc.ca`) at most once an hour, in memory per API process, one call at a time per file; a failure is kept 1 minute, doubled for each further failure in a row up to 1 hour. Caps: 8 MB a CSV, 1 MB the list, 300 calls a UTC day to both hosts together (after that, none until the next UTC day, and the source shows `failed`), 20-second timeout, redirects off HTTPS refused, Medi's User-Agent. It joins readings to stations on the id at the start of each CSV column header.
- It keeps each station's hourly readings from the last 9 days and 2 hours, and the last reading of each UTC day for the whole water year. The readings call loads `SD`, `SW` and `TA` at the same time; `PC` is loaded only for the daily water.
- `apps/api/internal/snowpack/bcstations.go` (domain) owns the `HourlyNetwork` port and the rules above. `stations.go` merges both networks and marks failed sources. `cmd/api/snowstations.go` adds `network` and `sources` to the answer.
- For the forecast scores work, `HourlyNetwork.DailyWater(id)` returns one station's daily snow water and cumulative precipitation (the last reading of each UTC day, in inches, oldest first): one entry for every day from the station's first reading to the newest day, with a nil value for a day with no valid reading, never 0. Each file is downloaded once for all stations. No route uses it yet ([ADR-0176](../architecture/adr/0176-bc-snow-stations-daily-cap-and-daily-water.md)).
- Tests: `go test ./internal/providers/bcsnow/ ./internal/snowpack/ ./cmd/api/`. The samples in `bcsnow/testdata` were written by hand in the live shape of 2026-12-29, because the build sandbox can't reach the source: St. Leon Creek's station is the real feature; the other stations and every value are made up, with empty cells, a non-number, a negative value, a column with no id and a station missing from one file.
- Decisions: [ADR-0174](../architecture/adr/0174-bc-snow-stations.md), [ADR-0176](../architecture/adr/0176-bc-snow-stations-daily-cap-and-daily-water.md). Security: [British Columbia snow stations](../security/bcsnow.md).
