---
title: CAIC's reported avalanches are collected for everyone's Colorado reads and served only to CAIC's readers
status: proposed; extended by ADR-0338, which serves them on `GET /avalanche/map` too; changed by ADR-0345, which lets Claude's `list_nearby_avalanches` read them and tells other accounts that some records are limited; extended by ADR-0357, which collects CAIC's field reports too; amended by ADR-0939: a job collects once a day, and a read never does
date: 2026-12-31
---

# ADR-0327: CAIC's reported avalanches are collected for everyone's Colorado reads and served only to CAIC's readers

## Context

The Colorado Avalanche Information Center (CAIC) publishes the avalanches reported to it through a feed its own site reads. The feed has no key and no documentation, and its robots.txt has no rules. CAIC's terms prohibit robots and reuse without permission. Andy chose on 2026-12-30 to read it and show it only to named accounts, under the risk already accepted for CAIC's Regional Discussion ([ADR-0144](0144-caic-regional-discussion-for-named-accounts.md)). That ADR covers reading on demand for one of those accounts. It says nothing about collecting and keeping records.

On 2026-12-31 Andy decided where the account check goes: "The scheduled job shouldn't care about who has access, just get the data. The authorization check should apply on the serving itself."

Medi already stores avalanche reports of every source in one form ([ADR-0287](0287-stored-avalanche-reports.md)). Its collector asks for a range of days. CAIC's feed has pages instead, newest first, and the pages shift as reports arrive.

## Decision

- **Collecting knows nothing about readers.** The collector never sees the setting or the choices that name them, and works the same when there are none. The plain setting `MEDI_CAIC_COLLECT` turns it on. It is on in prod and off everywhere else.
- **A read starts it.** A read of a point in or near Colorado, whoever asks, starts a collection when the last one is more than 30 minutes old, as for Avalanche Canada. "Near" is a box a little over 50 km wider than the state. A read waits at most 10 seconds, for all sources together. After a failure Avalanche Canada is tried again a minute later, but CAIC 30 minutes later, so a fault there never makes Medi ask more often.
- **Serving decides who sees it.** The store's query takes an access value. Its zero value leaves CAIC out, so a caller that says nothing gets nothing. Only `GET /avalanche/activity` sets it, from `isCAICReader`, the check the Regional Discussion uses. The filter comes before any count, and the credit is left out too, so another account can't tell that Medi has CAIC records.
- **Two keys in Firestore.** The text field that finds reports near a point starts with `caic_` for CAIC's. Another account's query is a range that can't match such a value. It is still one field, so no new index is needed.
- **A second kind of source, read by page.** A collection reads the first page whole, then goes on until a page holds a stored report, at most 5 pages. Then it reads at most 5 older pages. Requests are at least 2 seconds apart and a page has at most 100 reports. Reports are saved by CAIC's ID.
- **The place is written down before the next page is asked for.** When a new page holds no stored report, its place is written before its reports are: otherwise a collection that dies in between would leave reports the next one takes for old ones, and the pages behind them would be lost. The older pages go on from the page the last collection stopped at, which is read again: a report removed at CAIC since then moves the ones after it back a page. When 5 pages don't reach a stored report, or a request fails before one is reached, the pages from there are a gap. It is read before the rest of the history, until a page holds a report stored before the gap began. An empty page is no proof of either: the collection stops there, the next one asks for it again, and it closes a gap only when still empty a day later.
- **The history ends** at the first page with nothing newer than water year 2011 (from October 2010), or at an empty page that is still empty a day later. One empty answer proves nothing.
- **A refusal stops it until a person acts.** On a 401, 403 or 429, or a robots.txt that disallows the feed, `blockedAt` is set in the source's state and nothing is asked again until a person clears it ([runbook](../../runbooks/caic-readers.md)). Robots.txt is read at the start of every collection. The Regional Discussion, on another host, keeps its own one-day pause.
- **What is dropped:** a record dated more than a day ahead, without coordinates, or not approved. A stored record that is no longer approved is hidden.

## Consequences

- Medi keeps copies of CAIC's records while nobody may see them, if there are no readers.
- A Colorado read that finds the store old takes up to 10 seconds, for every account. Cloud Run gives the API little CPU after the answer, so a collection may stop there. The next one goes on from the page it wrote down.
- The backfill gains 4 new pages a collection, so 10,000 records take about 25 collections.
- Each collection reads up to 100 documents for every page it looks up, and writes only reports that changed.
- A report CAIC adds with an older date, far enough back that it isn't on the first page, is missed once the backfill has passed that place. So is an edit there.
- A record CAIC deletes stays in Medi, because its absence from a page proves little.
- For a day after the first empty page, the history isn't called complete.
- After one failed request, CAIC's readers get older avalanches, marked `stale`, for at least 30 minutes.

## Options not taken

- **A scheduled job:** more infrastructure, and requests to CAIC when nobody looks at Colorado.
- **Collect only for readers:** Andy decided against it, and it would tie the collector to the list.
- **Filter after the query:** every new caller would have to remember it, and counts could leak.
- **A separate collection for CAIC:** a second store to keep in step for the same kind of record.
- **Start the backfill again when 5 pages aren't enough:** simpler than a gap, but it asks CAIC for the whole history again after one failed request.
