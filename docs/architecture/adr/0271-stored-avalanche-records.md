---
title: Avalanches and field reports are stored in Firestore and collected on a read
status: proposed
date: 2026-12-31
---

# ADR-0271: Avalanches and field reports are stored in Firestore and collected on a read

Supersedes the in-memory list, the left-out caught count and the single code set of [ADR-0065](0065-avalanche-canada-public-reports.md). Its route, its 50 km and 7 days, and its rule never to keep the poster stand.

## Context

Medi kept Avalanche Canada's public reports in memory for 30 minutes (MEDI-77). A restart lost them, a failure left nothing to show, and nothing older than 7 days existed. Later tickets need a list over 30 days, a map, a rose and US sources (MEDI-690). Avalanche Canada answers for all of Canada, at most 31 days at once, back to 2016. No new infrastructure is allowed: no scheduler and no index.

## Decision

- **One record per report, with its avalanches inside it**, in Medi's codes whatever the source, plus the source's own codes so `GET /avalanche/reports` answers as before. It has no field for who posted it or for photos. The count of people caught is now kept; ADR-0065 left it out.
- **Firestore, one subcollection a source:** `avalancheSources/{source}/reports/{sourceId}`, and the collecting state in `avalancheSources/{source}`. Reading one source by date needs only the index Firestore makes by itself, and a later ticket can leave a source out for some accounts by not reading it.
- **A read collects.** When the last collection that worked is over 30 minutes old, the read collects the last 7 days first (back to the last collection, at most 30 days, after a quiet spell; days before that are fetched like the older months, and first). A lease in the state document, taken in a transaction, lets one run at a time collect. On failure the stored reports are served and the source is `stale`. `GET /avalanche/reports` and the AI summary can't say `stale`, so they fail instead when the last collection that worked is over 6 hours old or no stored report is near: an outage must not read as "nobody posted".
- **Up to 2 older months a run** (a gap from a quiet spell counts against the 2), after the answer has gone, because they can take longer than the web portal waits (15 seconds). Progress is in the state document.
- **A report the source stops listing is hidden, not erased:** it gets `removedAt`. Only a complete, non-empty answer for the last days marks one, and never on the first day asked for: Medi has no recorded answer that shows Avalanche Canada includes that whole day, and a wrong mark would hide a live report for good. An older month is fetched once and marks none. This is an interim choice; whether to erase is still open for Andy.
- **On the Firestore emulator the source is a set of samples**, so local use never asks the live site.

## Consequences

- Avalanche Canada gets at most 3 calls per 30 minutes until 2016 is reached, then 1.
- Per collection about 340 Firestore reads and a few writes. The older months write about 40,000 documents once, under $0.10.
- The first read after 30 quiet minutes waits for Avalanche Canada, as before.
- Cloud Run gives a process little CPU between requests, so an older month may fail and be asked for again. The digest job moves it along too: before it ends it waits up to 90 seconds, inside its own 9 minutes, for the months it started.
- Nothing deletes a record. A report taken down after 7 days stays visible.

## Options not taken

- One document per avalanche: a report with none needs a placeholder, and hiding one report means finding all its documents.
- One collection for every source: a query by source and date needs an index deployed before the code.
- A Cloud Scheduler job: it needs infrastructure, which the ticket rules out.
- Fetching the older months before answering: a page could wait 30 seconds or more.
