---
title: British Columbia's snow stations come from the province's open CSV files and station map
status: proposed; its 9 days of hourly readings superseded for snow water by ADR-0934, which keeps the whole season
date: 2026-12-30
---

# ADR-0174: British Columbia's snow stations come from the province's open CSV files and station map

## Context

`GET /snow/stations` lists the SNOTEL stations near a point ([ADR-0077](0077-snotel-measured-snow-depth.md)). SNOTEL covers only the western US and Alaska, so a point in Canada shows none. Andy wants Canada covered (2026-12-29).

British Columbia runs about 180 Automated Snow Weather Stations. Checked live on 2026-12-29, with no key:

- Readings are four CSV files for the current water year (from October 1) at `https://www.env.gov.bc.ca/wsd/data_searches/snow/asws/data/`: `SW.csv` (snow water, mm), `SD.csv` (snow depth, cm), `PC.csv` (cumulative precipitation, mm) and `TA.csv` (air temperature, °C). Each is wide: a `DATE(UTC)` column, then one column per station headed `<id> <name>`. They were 0.8 to 1.6 MB with about 2,160 rows, and grow one row an hour. The newest row is mostly empty, because stations report late.
- The station list is one GeoJSON answer from the province's open map service (`openmaps.gov.bc.ca`), 183 stations in about 77 KB, with id, name, elevation in metres and status.
- The licence is the Open Government Licence - British Columbia: reuse with attribution.

Alberta also has stations, but its public route has no station list and no stated terms, so it is left out.

## Decision

- **A second adapter behind a new port.** `internal/snowpack` owns `HourlyNetwork` (stations, every station's recent hourly readings, and one station's daily water). `internal/providers/bcsnow` implements it and imports the domain, not the other way round. `cmd/api/app.go` passes it to `snowpack.NewService`.
- **The adapter caches whole files.** Each CSV is fetched at most once an hour and the station list at most once a day, in `internal/ttlcache`, one call at a time per file; a failure is kept 1 minute. Bodies are capped (8 MB a CSV, 1 MB the list), requests time out after 20 seconds, redirects off HTTPS are refused, and every request sends Medi's User-Agent.
- **Convert at the edge.** The adapter turns millimetres and centimetres into inches, metres into feet and °C into °F, and keeps only the last 9 days and 2 hours of hourly readings (enough for a 7-day rise from a reading 48 hours old) plus the last reading of each UTC day. Empty, non-number and implausible cells are missing, never 0.
- **Only near British Columbia.** The service asks the province only for a point inside a box around it, so US points make no new calls. There, both networks' stations are merged, nearest first, at most 3 within 15 miles.
- **Hourly rules.** A station's current value is its newest non-empty reading within 48 hours; a station with none of any kind is left out. New snow over 24 hours, 3 days and 7 days is the rise in depth from 24, 72 and 168 hours before the newest depth, never below 0. The day shown is in UTC-8.
- **Each source fails on its own.** The answer lists each source asked in `sources`, with its credit, and marks it `failed` when its list or readings could not be fetched; the other source's stations still come back. With no station at all, the route answers 502 when SNOTEL's list failed or every station in range failed. British Columbia's list failing alone does not: the box around the province covers northern Washington, Idaho and Montana, where most points have no British Columbia station in range. An empty active-station list counts as a failure, since the live list always has stations. The Areas page glance keeps to SNOTEL stations.
- **Credit.** The answer's `sources` entry for British Columbia carries the province's name, the dataset link and the licence's attribution statement; every station carries its network name.

## Consequences

- A point in British Columbia gets nearby measured snow from the same route, in the same shape, with no web change.
- Cold, the first British Columbia request makes 4 calls (the list and 3 files) at the same time; after that, at most 4 an hour and 1 a day per API process, whatever the traffic.
- The forecast scores work can read each station's daily snow water and cumulative precipitation through the port.
- The files grow through the year; the 8 MB cap leaves room for a full water year at today's row size (R-MEDI-354).

## Alternatives considered

- **The ticket's 4 MB cap per CSV.** At about 740 bytes a row the largest file passes 4 MB around mid-May, which would fail the source for the rest of the water year. 8 MB covers the full year.
- **One station at a time.** The province publishes no per-station API; the files are the stable public route.
- **Keep every hourly reading in memory.** About 350,000 values a file by summer; 9 days of hours and one value a day are all the service and the scoring work need.
- **Alberta's stations.** No station list or terms on its public route.
