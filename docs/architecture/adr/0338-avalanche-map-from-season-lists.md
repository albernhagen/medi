---
title: The avalanche map reads one prepared list per source and season
status: proposed; changed by ADR-0345, which adds Claude's `list_nearby_avalanches` as a third reader of CAIC's avalanches and tells other accounts that some records are limited, and by ADR-0970, which puts field reports in the lists
date: 2026-12-31
---

# ADR-0338: The avalanche map reads one prepared list per source and season

## Context

The Areas map will show avalanches in any box and for any range of days: a week, a month, a season or all of them. Medi stores the reports one document each ([ADR-0287](0287-stored-avalanche-reports.md)). The Colorado Avalanche Information Center (CAIC) alone has about 45,500 avalanches since October 2010, and only a few accounts may see them ([ADR-0327](0327-caic-avalanches-stored-for-its-readers.md)).

Firestore charges for each document read. The first 50,000 a day are free. A person who moves a map asks many times a minute, so one move must cost a fixed, small number of reads. The answer also counts every avalanche that matched, so reading only a part of them isn't enough.

## Decision

**Prepared lists.** `avalancheSeasons/{source}_{first year}` holds every report of one source and season (October 1 to September 30) that tells of an avalanche: its ID, day, point, and each avalanche's size, trigger, type, problem, aspects and elevation bands. The list is compressed JSON in one field. A map request reads the lists of the seasons it asks for, filters and counts in memory, and groups when more than 500 avalanches match. When it lists them one by one, it also reads their report documents, for the link and the text.

**The store keeps the lists.** Saving or hiding reports changes their season's list in a transaction, and only then the reports. If either fails, the reports still look changed to the next collection, which does both again. The source may drop a report before then, and the list would keep it. So `writing` in the source's state is true while a write runs. After a write that failed, or that a collection stopped in, `indexVersion` is cleared and every list of the source is made again. A collection that stops at another time clears nothing: Cloud Run may stop many in a row between two of CAIC's pages, and starting over each time might never reach the oldest season. A report whose day is corrected moves to its new season.

**Older reports.** Each collection also makes the lists of some past seasons from the reports stored before this change, newest first, until it has read about 5,000. `indexedTo` in the source's state says how far it got. Until a season is done, an answer that covers it has the status `stale`. A source that isn't asked (`MEDI_CAIC_COLLECT` off, or CAIC refused Medi) has no collections, so a request starts a run that only makes lists: it reads Firestore only, under the same lease, at most one every 30 minutes while some are missing. A season with no report to list gets no document.

**Limits.** A box is at most 60 degrees by 120. Seasons before 2010 and after today are never read. Two answers are made at a time, because one over all seasons holds some 60,000 avalanches in memory. A list is at most 700,000 bytes, about 19,000 reports. Over that, the oldest are left out, `cut` is set and the status stays `stale`.

**Repeated requests** get the same answer from memory for 5 minutes. The key is the box, the days, the filters and whether the account reads CAIC. That is asked anew for each request, so someone who is turned off gets no kept answer.

**CAIC** has lists of its own. The store returns a list or a report's text only when the request's `Access` allows the source, and without it the credit is left out before anything is counted, as for `GET /avalanche/activity`. This route is the second one that sets `Access`.

## Read counts

Measured by `TestMap_ReadsAFixedNumberOfDocumentsHoweverManyAvalanches` on 45,500 made-up CAIC avalanches in 16 seasons and 16,500 of Avalanche Canada's in 11, with a box around Colorado. The test counts what Firestore bills: a document found, or one asked for that isn't there.

| Request                                    | Avalanches | Reads |
| ------------------------------------------ | ---------- | ----- |
| Every season, a CAIC reader                | 59,551     | 36    |
| Every season, any other account            | 15,653     | 19    |
| One whole season, a CAIC reader            | 4,344      | 4     |
| A week, a CAIC reader, listed one by one   | 174        | 178   |
| The same request again within 5 minutes    | any        | 0     |
| The most one request can read (17 seasons) | 500 listed | 536   |

Two reads of each count are the sources' states. When a request also starts a collection, that has its own reads. A new season adds two to the largest count each year.

9,000 reports take 331,000 bytes in a list, 37 each. A season has about 2,800 of CAIC's on average.

## Consequences

- Reads depend on the number of seasons and on how many avalanches are listed, never on how many are stored. Even at 536 reads, the free 50,000 cover 93 new requests a day. After that 100,000 reads cost a few cents.
- A save reads each changed report's stored day, and reads and writes one list for each season it touches. It also changes the source's state twice, for `writing`.
- After the deploy, about 10 collections of each source are needed before every season is listed. They read each stored report once.
- A write that failed or stopped midway costs the same again: every stored report of the source is read once more, and answers are `stale` for the seasons not yet redone.
- An avalanche's position and codes are stored twice. Deleting a source's reports means deleting its lists too ([runbook](../../runbooks/caic-readers.md)).
- A map answer can be 5 minutes behind the store.
- A new filter on a field that isn't in the lists needs a higher `indexVersion`, and the lists are then made again.

## Options not taken

- **Queries on a stored geohash or cell plus the day:** each avalanche in the box is one read. All of Colorado's seasons would be 45,500 for one map move, and a busy month about 800. A limit on the query would bound that and make the counts wrong.
- **Ready-made counts per cell and season:** fewer bytes, but the size, trigger, aspect, band and month filters would each multiply the cells, and a box's edge would cut through them.
- **One list per month:** a week would read less data, but all seasons would be about 400 reads.
- **The texts in the lists:** saves up to 500 reads when avalanches are listed, and makes a season several times larger than one document may be.
- **The lists kept in memory between requests:** saves at most 36 reads a request, and would hold tens of megabytes of the API's 512.
- **Reading each source's history again to fill the lists:** CAIC would be asked for some 450 pages that Medi already has.
