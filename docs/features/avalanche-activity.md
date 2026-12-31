# Avalanche activity

Medi stores the avalanches and field reports people post, in one form for every source, and answers what happened near a point over 7 or 30 days (MEDI-690, [ADR-0287](../architecture/adr/0287-stored-avalanche-reports.md)). There are two sources:

- Avalanche Canada's Mountain Information Network, where the public posts what it saw.
- The Colorado Avalanche Information Center (CAIC), only for the [CAIC readers](../runbooks/caic-readers.md), the accounts Andy names (MEDI-691, [ADR-0318](../architecture/adr/0318-caic-avalanches-for-caic-readers.md)). See [CAIC](#caic) below.

## Product

No new screen yet; later work reads the route. The [public reports section](avalanche-canada-reports.md) and the [AI summary](ai-summary.md) look the same, and now read stored reports. They keep working for a day when Avalanche Canada's site is down.

## The route

`GET /avalanche/activity?latitude=&longitude=&days=7|30` (signed in, under the per-user rate limit) looks within 50 km of the point. The days are UTC dates.

| Field     | Meaning                                                                                                                                                                                                                                                                                    |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `reports` | The newest 200, newest first. Each has `source`, `id`, `url`, `date`, `latitude`, `longitude`, `distanceMiles`, `title`, `region`, `text`, `sawAvalanche`, `incident`, `caught`, `killed` and `avalanches` (`size`, `relativeSize`, `trigger`, `type`, `problem`, `aspects`, `elevations`) |
| `total`   | How many reports were found, listed or not                                                                                                                                                                                                                                                 |
| `summary` | Counts over every report found: `avalanches`, `largestSize`, `personTriggered`, and `rose`, the number of avalanches for each `aspect` and `elevation` band. An avalanche on two aspects counts under both; one with no aspect or band counts under `unknown`. Empty cells are left out    |
| `sources` | One credit per source: `id`, `name`, `url`, `status` and `collectedAt`                                                                                                                                                                                                                     |

A source's `status`:

- `ok`: it was read in the last 30 minutes, for all the days asked for.
- `stale`: its stored reports are older than that, because it failed, was slow, or is being read right now. Or some of the days asked for are not read yet: they are in a gap, or the backfill has not reached them.
- `failed`: it was never read. An empty answer then says nothing about avalanches.

400 for bad coordinates or other days. 503 `store_unavailable` when Firestore can't be read.

`title`, `region` and `text` are strangers' words: show them as text, never as HTML. A point far from Canada and Colorado gets no reports, because no source covers it. The answer is sent with `Cache-Control: private, no-store`, because it depends on the account.

## Architecture

- `internal/avalanchelog`: the record, Medi's codes, and `Service`, which decides when to collect. Ports: `Source` and `Store`.
- `avalanchelog/avcanlog`: Avalanche Canada's reports turned into Medi's codes, over `internal/providers/avcan`. The made-up samples are in `avcanlog/avcanlogtest`, which only the tests and two test tools use.
- `avalanchelog/firestorelog`: the store. `avalanchelog/memorylog`: the same in memory, for the `summarize` command and tests. Both pass the contract in `avalanchelogtest`.
- `avalanchelog/caiclog`: CAIC's records turned into Medi's codes, over `internal/providers/caic`, behind the port `PagedSource`, whose collecting is in `pages.go`. The invented samples are in `caiclog/caiclogtest`.
- Readers: this route, and `avalanche.ReportsService` for `GET /avalanche/reports` and the AI summary, which takes only Avalanche Canada's reports.

## Collecting

This is how Avalanche Canada is collected; [CAIC](#caic) differs. There is no schedule. When a read finds the source's last successful collection more than 30 minutes old, it starts one:

1. It takes a 2-minute lease on `avalancheSources/{source}`, so only one collection runs, whichever process asks.
2. It asks for the last 7 days and writes the reports that are new or changed.
3. It marks stored reports the source no longer has as removed (below).
4. It asks for two older periods of up to 31 days, and writes down how far it got after each one. The days of a gap come first. Then comes the backfill, which goes back from today until 2016-01-01.

A **gap** is the days nobody collected: when the last collection was more than 7 days ago, step 2 doesn't reach back to it. The gap starts 7 days before that last collection, because people post late, and is read from its newest day back. A gap of up to 31 days is closed in one request. If another one opens before it is closed, the two are read as one.

The read waits at most 10 seconds, then answers with what is stored. After a failure the next try is a minute later, and step 4 is skipped. An answer in which no report can be read counts as a failure. So does an older period that has reports when none of them can be stored: the backfill or gap stays at that period and asks for it again, so a period Medi reads wrongly is not lost. The log line `avalanche backfill` gives each period, whether it was in a gap, and its number of reports. To read the whole history again, for example after a wrong field name in the older shape is corrected, raise `backfillVersion` in `service.go`. The next collection then starts the backfill again from today, at the same two requests a collection, and writes each report over the stored one with the same source ID. Version 2 did this, because version 1 stored older avalanches without their elevation bands (MEDI-822).

## Removed reports

When a report from the last 7 days is no longer in Avalanche Canada's answer, Medi sets `removedAt` on it and leaves it out of every route, count and AI summary. The stored record stays. If the report comes back, it shows again.

An answer that is empty, or holds an item Medi can't read, marks nothing. Neither does the backfill or a gap. A report dated on the first of the days asked for is never marked, because it isn't known whether Avalanche Canada gives all of that day. A report removed at the source after its first week is not noticed.

**Still open:** hiding instead of erasing is an interim choice. Andy will decide whether Medi should erase its copy.

## CAIC

CAIC's terms prohibit robots and reuse without permission. Andy accepted that risk for the CAIC readers only, so the limits here are requirements.

**Who sees it.** A CAIC reader gets CAIC's records, their counts and a credit, for a point in or near Colorado. For every other account the route behaves as if CAIC had none. The store query itself leaves them out unless the API says the account is a reader (`avalanchelog.Access`). The AI summary, the glance, `GET /avalanche/reports` and the email never have them.

**What it reads.** `GET https://api.avalanche.state.co.us/api/v2/avalanche_observations?page=&per=100`, newest first. Each record is one avalanche and becomes a report with one avalanche. Left out:

- records dated more than 1 day ahead (CAIC has some years ahead)
- records without coordinates
- records whose field report isn't `approved`

HTML entities are decoded and the text is kept as plain text. The day is the one in Colorado. `url` is the report's own page when that is on CAIC's site, else CAIC's site. `title` is empty, because CAIC gives none.

**When.** `MEDI_CAIC_COLLECT` switches it, on in production only. It doesn't matter who may see the records or who asks. A read of a point in or near Colorado starts a collection when the last one, or the last failure, is more than 30 minutes old. One collection makes these requests, at least 2 seconds apart:

1. robots.txt.
2. The newest page. When it holds no record stored before, up to 4 more pages until one does. If none does, the next collection goes on from there.
3. At most 5 pages of the backfill, back to October 1, 2010 (water year 2011). It starts with the page the last collection stopped at, because records move between pages.

The place is written down after each page, so a collection that is cut short loses nothing.

An empty page could be CAIC's mistake, so it keeps the place and ends that collection's reading. It counts as the end of the feed only when a collection at least a day later finds it empty too. The log then has `avalanche backfill ended at an empty page` or `avalanche gap ended at an empty page`, with the day reached. [The runbook](../runbooks/caic-readers.md#when-the-history-stops-early) says what to do when that is too early.

To read everything again after a wrong mapping is corrected, raise `pagesVersion` in `pages.go`.

**Removed records.** A stored record that a page shows as no longer approved is hidden. So is one missing from the days the newest page holds whole.

**Blocked.** After a 401, 403 or 429, or a robots.txt rule against the feed, Medi stops asking CAIC and sets `blockedAt`. Stored records are still served, marked `stale`. [The runbook](../runbooks/caic-readers.md) says how to clear it.

## Source rules

- **Credit.** Every answer names each source with a link. Avalanche Canada's rule is a credit with a link to avalanche.ca.
- **The poster.** Names, user IDs and photos are dropped as the answer is decoded. They are never stored, logged or returned.
- **Links.** The address of a single Avalanche Canada report isn't known, so `url` is the network's page.
- **The two shapes.** Reports up to about 2024 come without `date` and `avalanches`. Medi stores them with their text and no avalanche, unless they have an `observations.avalanche` part. That part gives elevation bands as a list of `btl` (below treeline), `tln` (near treeline) and `alp` (above treeline). An avalanche with two bands keeps both, so it counts under both in the rose. One item that can't be read costs only itself.
- **The day** is the one the poster typed, or the day it was posted when that is missing or in the future.

## The record

`avalancheReports/{source}_{source's ID}`:

| Field                                 | Meaning                                                                                                                         |
| ------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------- |
| `source`, `sourceId`, `url`           | Where it came from                                                                                                              |
| `observedOn`, `postedAt`              | The day of the observation (YYYY-MM-DD) and when it was posted                                                                  |
| `latitude`, `longitude`, `region`     | Where                                                                                                                           |
| `title`, `text`                       | The poster's plain text, cut at 1,000 and 20,000 bytes                                                                          |
| `activities`, `instability`           | The source's codes                                                                                                              |
| `sawAvalanche`                        | Whether the poster saw an avalanche                                                                                             |
| `incident`                            | Whether the source marked it as an accident or a close call. Only CAIC does                                                     |
| `caught`, `killed`                    | People, over the whole report. Absent when not given; Avalanche Canada gives no `killed`, and CAIC neither                      |
| `avalanches[]`                        | None, one or several, at most 20                                                                                                |
| `avalanches[].destructiveSize`        | 1 to 5, such as 2.5                                                                                                             |
| `avalanches[].relativeSize`           | R1 to R5 as a number. Avalanche Canada gives none                                                                               |
| `avalanches[].trigger`                | `natural`, `person`, `explosive`, `other` or `unknown`                                                                          |
| `avalanches[].type`                   | `slab`, `loose`, `cornice`, `glide` or empty. Avalanche Canada's comes from the problem                                         |
| `avalanches[].problem`                | `stormSlab`, `windSlab`, `persistentSlab`, `deepPersistentSlab`, `wetSlab`, `looseDry`, `looseWet`, `cornice`, `glide` or empty |
| `avalanches[].aspects`, `.elevations` | Compass points; `belowTreeline`, `nearTreeline`, `aboveTreeline`                                                                |
| `avalanches[].given`                  | The source's own codes, each kind cut at 100 bytes                                                                              |
| `sourceDay`, `cellDay`                | For queries: `avcan_2026-12-24`, and the whole degrees and day, `51_-118_2026-12-24`. CAIC's starts with `caic_`                |
| `hash`, `collectedAt`, `removedAt`    | A hash of what the source said, when Medi last wrote it, and when the source was found to no longer have it                     |

`avalancheSources/{source}` holds `collectedAt`, `failedAt`, `backfilledTo`, `backfillVersion`, `gapFrom`, `gapTo`, `lease` and `leaseUntil`. CAIC's also holds `blockedAt` and its place in the pages: `backfillPage`, `gapPage`, `gapSince` and `emptySince`. Neither collection expires.

## Running it locally

There are five made-up reports near Rogers Pass and Whistler, in both of Avalanche Canada's shapes. Their dates move with today. To see them, sign in and open `/forecast` at 51.30, -117.52, or call the route with a test account's token.

- **The [made-up-data stack](mock-data.md)** needs no extra step. The API asks the stand-in for `api.avalanche.ca` with its real client and gets these reports.
- **The normal stack** (`docker compose up`) reads the live site. To store the made-up reports in its Firestore emulator, run this from `apps/api`:

```sh
FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099 \
  go run ./cmd/mockseed -project demo-medi -avalanche-reports
```

They count as just collected, so the API doesn't ask the live site for 30 minutes. A later read does. With no internet, the made-up reports stay and are marked `stale`. With internet, the live reports come in and the made-up ones of the last 7 days are hidden as removed; run the command again to bring them back. The command also adds the made-up-data stack's test accounts.

CAIC is not collected locally. In the made-up-data stack, `export MEDI_CAIC_COLLECT=true` before starting it collects three invented avalanches near Red Mountain Pass from the stand-in, and `owner@example.com` sees them, marked `stale` for the first day. Don't turn it on in the normal stack: that reads CAIC's real site.

The [browser tests](browser-tests.md) use their own stand-in API and don't reach this store.

`FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/avalanchelog/` from `apps/api` runs the store's contract and the samples against the emulator.
