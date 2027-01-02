---
title: Avalanche reports are stored in Firestore in one form for every source, and collected when a read finds them old
status: proposed; extended by ADR-0327, which adds CAIC as a source read by page, for its readers only, and by ADR-0338, which adds a list of each season for the map; amended by ADR-0939: a job collects once a day, and a read never does
date: 2026-12-31
---

# ADR-0287: Avalanche reports are stored in Firestore in one form for every source, and collected when a read finds them old

## Context

Medi will show what avalanches happened near a point over a week or a month, and later compare seasons. Until now the public reports of Avalanche Canada's Mountain Information Network lived in one 30-minute list in the API's memory ([ADR-0065](0065-avalanche-canada-public-reports.md)). It held 7 days, in Avalanche Canada's own codes, and was lost on every restart. A US source comes later, and some accounts may not be allowed to see every source.

Avalanche Canada's API takes at most 31 days a request, back to at least 2016, and answers in two shapes. It has no filter by place. Medi's API runs on Cloud Run with its CPU off between requests, and this work may add no infrastructure.

## Decision

- **One form.** `internal/avalanchelog` holds the record, its codes and the rules, behind two ports: `Source` and `Store`. Each source's adapter turns its codes into Medi's, in one place. An avalanche also keeps the source's own codes (`given`), because `GET /avalanche/reports` still answers with them.
- **A document is a report, with its avalanches inside.** The document ID is the source and the source's report ID. The title, text, position and people caught belong to the report, and a report is what the source adds and removes. A source that publishes single avalanches has one in each report.
- **Reads collect.** A read that finds a source's last successful collection more than 30 minutes old collects its last 7 days again, writes the reports that changed, and answers from the store. It waits at most 10 seconds, then answers with what is stored. No scheduler is needed, and nobody reading means no calls.
- **One collection at a time.** The source's state document in Firestore holds a 2-minute lease, taken in a transaction, so the API and the digest job never collect together. Reads in one process share one collection.
- **Failures.** The stored reports are served and the source is marked `stale`, or `failed` when it was never read. It is asked again after a minute.
- **Backfill.** After each successful collection, two older requests of 31 days walk back to 2016-01-01. The oldest day read is kept in the state document. Each request starts from the day the last one ended on, in case the source leaves its last day out. A period that has reports, none of which can be stored, counts as a failure, so the walk never passes a period it could not read. A version number in the state starts the walk again when it is raised.
- **Gaps.** When nobody read for more than 7 days, or the source was down that long, the days between are kept in the state document and read before the backfill, within the same two requests. Until then an answer that covers them is marked `stale`.
- **Hidden, not erased.** When a complete, non-empty answer for the last 7 days lacks a stored report from those days, the report gets a `removedAt` time and no route, count or summary uses it. If it comes back, it shows again. The first of the days is left out, because it isn't known whether the source gives all of it. This is an interim choice. **Whether to erase such reports instead is still open and is Andy's to decide.**
- **Finding reports near a point** uses one text field, the whole-degree cell and the day (`51_-118_2026-12-24`), and one range query for each of the 2 to 6 cells a 50 km circle touches. A range on one field needs no composite index, so no infrastructure change.
- **Made-up reports stay outside the product**, as [ADR-0285](0285-mock-data-comes-from-a-proxy.md) asks. The stand-in for Avalanche Canada's site answers with them, and `mockseed -avalanche-reports` writes them to a local emulator through the store.
- **The poster** is dropped while the answer is decoded, as before: no username, user ID or photo. The number of people caught is now kept.

This replaces ADR-0065's 30-minute list in memory, its empty answer to every failure and its leaving out of the caught count. The rest of ADR-0065 holds.

## Consequences

- The first read after 30 quiet minutes waits for Avalanche Canada, usually a second or two, and up to 10 seconds while the backfill runs. The backfill needs about 67 collections.
- A collection reads every stored report of the last 7 days once (172 for all of Canada in late December 2026) and writes only what changed. An answer near a point reads the reports of its cells and days.
- The backfill writes every report since 2016, which can pass Firestore's free 20,000 writes on a busy day and costs a few cents in all.
- `GET /avalanche/reports` can't say its reports are stale, so it fails, as before, once the last collection is more than 24 hours old.
- A month that keeps failing, or a gap that does, holds the backfill there. The log says which. That includes a month whose few reports all lack a place or a day.
- A report edited or removed at the source after its first week keeps its last form in Medi.

## Options not taken

- **Cloud Scheduler or a job to collect:** more infrastructure, and calls when nobody reads.
- **One document per avalanche:** repeats the report's text for each, needs a second kind of document for a report without one, and a removed report would be several documents.
- **Keep the list in memory and store only history:** two copies to keep in step, and a restart still asks the source.
- **Geohashes or a composite index on place and time:** the index is an infrastructure change, and whole-degree cells read few reports outside the circle.
- **Backfill after the answer is sent:** Cloud Run turns the CPU off then, so it would stall.
