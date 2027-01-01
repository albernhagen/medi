---
title: The map's season lists hold field reports too, and a request asks for them with include
status: proposed
date: 2027-01-01
---

# ADR-0970: The map's season lists hold field reports too, and a request asks for them with include

Extends [ADR-0338](0338-avalanche-map-from-season-lists.md) (the avalanche map reads one prepared list per source and season, so its reads don't grow with the number of avalanches). It replaces what [ADR-0357](0357-caic-field-reports-beside-its-avalanches.md) says about the map: that it and its lists don't change.

## Context

On 2026-12-31 Andy asked to see all observations on an area's map, not only avalanches. Medi stores them: field reports of the Colorado Avalanche Information Center (CAIC) since MEDI-763, and Avalanche Canada's public reports. Many tell of no avalanche, and the season lists left those out.

One event can be in the store twice. CAIC publishes the avalanches of a field report as records of their own. An avalanche names its report in `reportId`.

## Decision

- **Same lists.** A season's list now holds each field report, also without an avalanche: its ID, day, point, `reportId` and signs of instability. `indexVersion` goes from 1 to 2, so every list is made again from the stored reports. Texts stay out, as before.
- **Same route.** `GET /avalanche/map?include=reports` adds `fieldReports` to the answer. They have their own limit of 500 and the same 16 by 16 grid. Without `include` the answer is what it was.
- **Once.** A field report with an avalanche listed one by one isn't among the field reports. It is that avalanche's `fieldReport`, also when the report's own point is outside the box. Grouped avalanches have no card, so then every field report is among the field reports. The two are matched by `reportId`. An avalanche stored without one is matched by the address the two share, which works only when both are listed one by one.
- **Only from new lists.** A season's field reports are given only once its list is made with the latest `indexVersion`. An older list lacks Avalanche Canada's signs, and a report that noted collapsing would read as one that noted nothing.
- **`include=onlyReports`** gives every field report and no avalanche, for a map with its avalanches switched off. Otherwise a report with an avalanche would be on neither.
- **CAIC's rule is unchanged.** The lists and texts go through the same `Access`, and the key of a kept answer holds `include` and whether the account reads CAIC.

## Read counts

Measured by `TestMap_GivenFieldReports_ThenItsReadsAreBounded`, counted as in ADR-0338, in one season.

| Request                                                                                         | Reads |
| ----------------------------------------------------------------------------------------------- | ----- |
| A CAIC reader, more than 500 of both, grouped                                                   | 5     |
| Any other account, 500 field reports listed                                                     | 503   |
| A CAIC reader, 500 avalanches with a field report each, and 500 other field reports, all listed | 1,505 |
| The most one request can read (17 seasons)                                                      | 1,537 |

## Consequences

- After the deploy each stored report is read once to make the lists again, about 5,000 a collection for each source. Until a season is done, the answer for it says `stale` and its field reports are missing. Its avalanches are still there. The same happens while lists are made again after a failed write.
- A list grows by 32 to 36 bytes for each field report (9,000 made-up ones: 289,000 bytes for Avalanche Canada, 327,000 for CAIC). One list still holds about 19,000 reports.
- A request without `include` reads as many documents as before, but larger ones.
- A kept answer can be about 2 MB, twice as large as before, and 50 are kept.
- When the field reports are grouped and the avalanches are listed, a field report whose avalanche was stored without a `reportId` is counted beside it. The [runbook](../../runbooks/caic-readers.md#link-avalanches-stored-before-field-reports) gives those avalanches their `reportId`.

## Options not taken

- **A second list per season for field reports:** the avalanche map would read no larger a list. But each save would change two documents in step, and a request with both would read twice as many lists.
- **A query for the reports in the box:** each report is one read, also those that are only counted. A busy month in Colorado would be hundreds for one map move.
- **The browser takes out the reports that have an avalanche:** it can't when either is grouped, and the counts would be wrong.
- **A route of its own:** two requests for one map, which then have to be matched in the browser.
