---
title: Save Alberta's snow water each day for the season chart
status: proposed
date: 2026-12-30
---

# ADR-0204: Save Alberta's snow water each day for the season chart

Adds to [ADR-0188](0188-alberta-snowpack-against-normal.md), whose Alberta answer holds only the last 5 days of this winter. The rest of that ADR stands.

## Context

Alberta publishes each snow pillow station's last 5 days and nothing older without a token. The season chart near Banff, Lake Louise and Kananaskis therefore shows the normal and past winters but almost none of this one. A day not saved within 5 days is lost (MEDI-496).

## Decision

- **One more step in the `digest` command**, after the measured SNOTEL water ([ADR-0148](0148-measured-snotel-water.md)) and before the water history backfill, which can wait a day. It asks every station in the `absnow` data file (16), not only those near saved areas, so any place works later. Limits: one call a station, 20 stations and 30 seconds a run, 4 stations at a time with 6 seconds each, so slow stations never keep the later ones from their turn. Failures are logged and never change the emails, the report or the exit code.
- **Every run saves; there is no run log.** Each run first reads the station's saved days and writes only a day with a newer reading, or a corrected value for the same reading. A day with no reading is not written, so it never replaces a saved one. If the saved days can't be read, nothing is written for that station.
- **The days saved** are today and the 5 days before it in Mountain Standard Time, since the file's 5 days up to now start part way through the fifth day before. Today's reading is replaced by later runs.
- **One new Firestore collection**, `stationSnowWater/{network}_{stationId}_{date}`, such as `AB_05BB803_2026-12-30`, with `waterMm`, `readAt` and `recordedAt`. It is apart from `measuredWater`, which holds daily gains for scoring, not the water standing in the snow. Clients are denied like everywhere else.
- **A season is one query by document ID**, from `AB_05BB803_2026-10-01` to `AB_05BB803_2027-09-30`. Firestore always indexes document IDs, so no index or rule is added.
- **The season answer joins them in the domain.** `NewRecordNormals` takes the store (port `StationWaterStore`) and fills only the days the published record lacks. So the live 5 days win, and so does the CanSWE data file once it is refreshed to cover a saved season.
- **A saved season counts as a past season from 2026-27 on**, in the list, the bands and the normal, when it has at least 200 saved days. A shorter one is left out of all three.
- **When Firestore fails**, the answer has the published days only. It is kept for 1 minute, not the usual hours, so the line comes back soon. Reading the saved days has 5 seconds in all.

## Consequences

- This winter's line starts on the first day saved, 5 days before the first run at the earliest. October to that day stays a gap.
- About 144 more calls a day to `rivers.alberta.ca` (16 stations, 9 morning runs), 60 KB each, and about 850 small Firestore reads and 160 writes a day (today's reading is newer on every run).
- A season history costs up to 366 Firestore reads a station and season, at most every 6 hours for each API process. The summary reads none until October 2027, then the past saved seasons, at most hourly.
- A wrong high reading that the province later deletes stays saved, unless a newer reading arrives that day.
- The collection grows by 16 documents a day, about 5,800 a year. Nothing deletes them: they are the only copy.

## Options not taken

- A once-a-day run log like `measuredWaterRuns`: a second collection to save about 130 small calls, and later runs could not pick up newer readings.
- An index on station and date fields: works, but needs an index deployed before the code.
- Reading Firestore in the `absnow` adapter: an adapter would call another, and the rule for which value wins belongs in the domain.
