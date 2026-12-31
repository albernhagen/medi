---
title: CAIC's avalanches are collected without regard to readers, and served only to CAIC readers
status: accepted
date: 2026-12-31
---

# ADR-0318: CAIC's avalanches are collected without regard to readers, and served only to CAIC readers

Adds to [ADR-0144](0144-caic-regional-discussion-for-named-accounts.md) (up to 3 named accounts, the CAIC readers, see the text of the Colorado Avalanche Information Center) and [ADR-0287](0287-stored-avalanche-reports.md) (reported avalanches are stored in one form for every source).

## Context

Medi has no reported avalanches for Colorado. CAIC has a feed of them that needs no key, but CAIC doesn't document it, and its terms prohibit robots and reuse without permission. ADR-0144 covers only reading CAIC on demand, for a named account.

Andy decided two things:

- 2026-12-30: read the feed and show it only to the named accounts, under the risk already accepted for the Regional Discussion.
- 2026-12-31: "The scheduled job shouldn't care about who has access, just get the data. The authorization check should apply on the serving itself."

## Decision

**Collecting knows nothing about readers.**

- A second collector fills the store from ADR-0287. It has its own switch, `MEDI_CAIC_COLLECT`: on in production, off everywhere else. It never reads `MEDI_CAIC_OWNEREMAIL` or its secret. If collecting ever moves to its own job, that job gets no access to the secret.
- It runs like the first collector: a read of a point in or near Colorado starts it when the last collection is more than 30 minutes old, whoever asks. There is no clock-driven schedule yet.
- A collection reads robots.txt and the newest page of 100. When that page holds no stored record, it reads up to 4 more pages until one does. Then it reads at most 5 pages of the backfill, back to October 1, 2010, the start of water year 2011. Requests are at least 2 seconds apart. Each page is stored, and the place written down, before the next one is asked for.
- The feed can't be asked for days, and records move to later pages as new ones arrive. So records are saved by CAIC's ID, and each run starts the backfill at the page where the last one stopped.
- One empty page doesn't end the history, because CAIC could send it by mistake. It counts as the end only when it is still empty at least a day later.
- A 401, 403 or 429, or a robots.txt rule, sets `blockedAt` in the source's state. No process collects from CAIC again until a person clears it. The Regional Discussion comes from another CAIC host and keeps its own one-day pause.

**Serving decides who sees them.**

- The store query takes an access value. Its zero value leaves CAIC out, so code that says nothing gets nothing. Only `GET /avalanche/activity` sets it, from `isCAICReader`, the same check as the Regional Discussion's.
- In Firestore, the field used to find records near a point starts with `caic_` for CAIC's. A query for any other account can't match one, so no count or summary can include one. This needs no new index.
- Other accounts get no CAIC credit either. With no readers set, records are stored and served to nobody.
- The route always answers `Cache-Control: private, no-store`.
- The AI summary, the glance, the public reports and the email never ask for CAIC's records, not even for a reader.

## Options not taken

- **Collect only when readers are set, or only for a reader's request:** Andy's second decision rules it out. The data would also have gaps that depend on who visited.
- **Remove CAIC's records in the API handler, after the query:** one forgotten filter would show them or count them.
- **A `source` filter in the Firestore query:** a filter on one field and a range on another needs a composite index, an infrastructure change.
- **A Cloud Run job on a schedule:** more infrastructure, and requests to CAIC when nobody reads. The collector doesn't depend on the API, so a job can call it later.
- **Pause for a day after a refusal, as the Regional Discussion does:** this feed is read in bulk, so a refusal needs a person to decide.

## Consequences

- Medi keeps CAIC's records for good and reads the feed without a person asking for each page. CAIC may object. [The runbook](../../runbooks/caic-readers.md) says how to stop and how to delete them.
- No page calls `GET /avalanche/activity` yet, so nothing is collected until one does, or until a job runs the collector.
- The backfill is slow. A read waits at most 10 seconds and Cloud Run gives the API little CPU after that, so a collection often ends before its 5 pages. Until the backfill is done, the first read near Colorado in 30 minutes can take those 10 seconds, for any account.
- A record posted late, or changed, after enough newer ones have pushed it off the newest page is not noticed.
- Colorado means a box with a little over 50 km around the state. Elsewhere CAIC is neither asked nor credited.
