---
title: The British Columbia adapter keeps every hour of the season's snow water, to check depths against
status: proposed
date: 2027-01-01
---

# ADR-0934: The British Columbia adapter keeps every hour of the season's snow water, to check depths against

## Context

A failing snow depth sensor reads less than the water in the snow, which can't happen (MEDI-934). The adapter (`internal/providers/bcsnow`) leaves such a depth out by comparing it with the water of the same hour, or the closest within 3 hours.

Station history needs this for the last depth of every day since October 1, and that reading can be at any hour. [ADR-0174](0174-bc-snow-stations.md) keeps only 9 days and 2 hours of hourly readings, plus the last reading of each UTC day, and rejected keeping every hour in memory.

## Decision

- The adapter keeps every hourly reading of `SW.csv` for the season, as a 4-byte hour and a 4-byte value for each station.
- This replaces ADR-0174's limit on hourly readings for snow water only. Depth, temperature and precipitation are kept as before. The rest of ADR-0174 stands.

## Consequences

- With 160 stations reporting all 8,784 hours of a water year, about 1.4 million readings take 11.8 MB (measured on 2027-01-01 with a made-up file of that size). The old and new copies are both held while the hourly refresh parses, so about 24 MB at that moment. The API has 512 MiB.
- The file's 8 MB cap also bounds this memory.
- No new calls to the province.

## Alternatives considered

- **Keep only 9 days of hours.** Days older than that could not be checked, so past days would show the faulty depth that the forecast page hides.
- **Keep only the water near each day's last depth.** The depth and water files are fetched, parsed and cached separately, so reading the water file can't know which hours the depths need.
