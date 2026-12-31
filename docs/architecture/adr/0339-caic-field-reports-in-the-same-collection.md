---
title: CAIC's field reports are read in the same collection as its avalanches, and the two are joined when served
status: proposed
date: 2026-12-31
---

# ADR-0339: CAIC's field reports are read in the same collection as its avalanches, and the two are joined when served

## Context

Medi stores the avalanches reported to the Colorado Avalanche Information Center (CAIC) and serves them only to the accounts that may read its Regional Discussion ([ADR-0327](0327-caic-avalanches-stored-for-its-readers.md)). Cracking, collapsing and weak layers are signs of danger too, also when nobody saw an avalanche. CAIC's feed has them in a second list, of field reports. Andy asked for it on 2026-12-31, under the same rules: collecting doesn't know who the readers are, and a refusal stops everything.

The two lists overlap. An avalanche in the first names the report in the second it was seen in.

## Decision

- **One collection reads both lists**, one request at a time. They share one robots.txt check, one lease and one stop marker, which stay in the state of the avalanches, `avalancheSources/caic`. So the 2 seconds between requests hold for CAIC's host as a whole, in every process, and a refusal of either list stops both. Each list has its own place in its history. The field reports' place is in `avalancheSources/caicReports`.
- **The newest pages of both come first**, then the older pages of the field reports, then those of the avalanches. The avalanches' history goes back to 2010 and the reports' only to 1 October of the current season, so the short one doesn't wait for the long one. A list that fails doesn't stop the other.
- **Field reports are ordinary reports** in `avalancheReports` with the source `caic`, so the rule for who may read them in the store's query covers them with no change. Their ID starts with `report_`. An avalanche's ID can't hold an underscore, so the two never meet.
- **Joined when served.** An avalanche stores the ID of its field report. The answer puts it into that report when both are found. Nothing is joined in the store: either can arrive first, change or be hidden without a write to the other.
- **Signs of instability get Medi's codes** for every source: `cracking`, `collapsing` and `none`, with CAIC's own word for the strength. `none` needs the observer to say so for both. A missing answer gives no code, so silence never reads as stable snow.
- **One credit for CAIC**, `ok` only when both lists are.
- **Both histories are read again once.** Avalanche Canada's stored reports have no signs, and CAIC's stored avalanches don't name their report. Raising the two version numbers reads them again, at the usual pace.

## Consequences

- A collection makes at most 17 requests to CAIC instead of 11.
- Until the avalanches' history is read again, an older avalanche can show beside its field report.
- In a joined item, the avalanche's own place and day aren't shown, only the report's.
- Avalanche Canada's history back to 2016 takes about 65 collections to read again, and the days of the last two months are done in the first.
- In the first days of October the list may hold only reports from the season before, perhaps with newer ones above them that can't be used (not yet approved, or a wrong date). That counts as read, and those Medi has stay stored.

## Options not taken

- **A second collector with its own lease and schedule:** two processes could then ask CAIC at the same moment, and the stop marker would have to be checked in two places.
- **Join in the store:** every new avalanche or changed report would have to read and rewrite the other one.
- **Work out Avalanche Canada's signs when serving:** no second read of its history, but its codes would then be known outside its adapter.
