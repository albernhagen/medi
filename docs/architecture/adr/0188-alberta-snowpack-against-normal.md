---
title: Alberta snowpack against normal, from the province's stations and CanSWE's past years
status: proposed
date: 2026-12-30
---

# ADR-0188: Alberta snowpack against normal, from the province's stations and CanSWE's past years

## Context

`GET /snow/season` ([ADR-0171](0171-snowpack-against-normal.md), [ADR-0187](0187-bc-snowpack-against-normal.md)) answers from SNOTEL and British Columbia's stations. Banff, Lake Louise and Kananaskis sit east of the Continental Divide, so they got the nearest British Columbia station, a different snowpack. Andy asked for Alberta's own stations (MEDI-495).

Alberta publishes each snow pillow station's last 5 days as one JSON file a station on `rivers.alberta.ca`, about 60 KB, with no key. It publishes no normal and no past years without a token. MEDI-494 shipped a data file of 16 stations' daily snow water from CanSWE (the Government of Canada's historical snow water dataset, Open Government Licence - Canada), 1984 to July 2025.

## Decision

- **A third adapter behind the same port.** `internal/providers/absnow` implements `snowpack.WaterRecordNetwork`: its station list is the embedded `stations.csv` (no call), and a station's record is the embedded past years joined with the station's live file, which wins on a day both have. The domain's normal, bands, usual peak and season history are the ones British Columbia uses (`NewRecordNormals`, the old `NewBCNormals` renamed and kept as an alias), so a station needs 10 years on a day for a normal, and Akamina Pass 2, with 7, gets none.
- **One station rule across three networks.** The season service holds a list of record networks, each with its name, time zone (Mountain Standard Time for Alberta, which the files use all year), credit, area box and station limit. Alberta is asked only for a point in a box around the province, and at most 5 of its stations per answer, since each is its own call. A failed Alberta source leaves SNOTEL and British Columbia to answer, as ADR-0187 set out.
- **Snow water is read by name.** The adapter finds the column whose `ts_metadata` `parameter_name` is exactly `SW` and reads its `ts_data_sequence` position; `SW-SS`, a manual survey, is never read. A file for another station, without one `SW` column, or not in mm fails. A day's value is its last valid reading in Mountain Standard Time.
- **Limits.** Only stations in the data file with a valid id are asked; 1 MB a file, 20-second timeout, Medi's User-Agent, redirects off HTTPS refused, each station's answer reused for 1 hour, failures backed off from 1 minute to 1 hour, at most 600 calls a UTC day per process.
- **Credit.** The answer's `source` names the Government of Alberta for current readings and CanSWE, Government of Canada, for past years, and says the readings are provisional.

## Consequences

- This season's line holds only the last 5 days; earlier days are missing (`null`) and the web draws a gap. Past seasons end in 2024-25 until the data file is refreshed from a newer CanSWE version; season 2025-26 is absent, not invented.
- The data file (875 KB) is part of the API binary and parsed once per process, about 16 stations of 15,000 days each.
- A cold Alberta answer costs up to 5 calls of about 60 KB each, one a station, then none for an hour.
- The normal can differ from a published Alberta figure: CanSWE's record was cleaned of 100 glitch readings (data/README.md) and the median uses every year since 1984.
