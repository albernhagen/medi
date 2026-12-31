# Avalanche activity

Medi stores the avalanches and field reports people post, in one form for every source, and answers what happened near a point over 7 or 30 days (MEDI-690, [ADR-0287](../architecture/adr/0287-stored-avalanche-reports.md)). There are two sources:

- **Avalanche Canada's** Mountain Information Network, where the public posts what it saw. Everyone signed in gets it.
- **The Colorado Avalanche Information Center (CAIC)**, whose feed lists the avalanches reported to it (MEDI-691, [ADR-0327](../architecture/adr/0327-caic-avalanches-stored-for-its-readers.md)) and the field reports people send it, with or without an avalanche (MEDI-763, [ADR-0339](../architecture/adr/0339-caic-field-reports-in-the-same-collection.md)). Only CAIC's readers get it: the accounts that may read [CAIC's Regional Discussion](caic-regional-discussion.md).

## Product

No new screen yet; later work reads the route. The [public reports section](avalanche-canada-reports.md) and the [AI summary](ai-summary.md) look the same, and now read stored reports. They keep working for a day when Avalanche Canada's site is down. Neither ever holds a CAIC record, and no email does.

## The route

`GET /avalanche/activity?latitude=&longitude=&days=7|30` (signed in, under the per-user rate limit) looks within 50 km of the point. The days are UTC dates.

| Field     | Meaning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                   |
| --------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `reports` | The newest 200, newest first. Each has `source`, `id`, `url`, `date`, `latitude`, `longitude`, `distanceMiles`, `title`, `region`, `approximateLocation` (true when CAIC hides the exact place), `text`, `instabilitySigns`, `weakLayers` (plain text, one line for each snowpack observation), `sawAvalanche`, `caught`, `killed`, `incident` (true when CAIC marked it as an accident or a close call) and `avalanches` (`size`, `relativeSize`, `trigger`, `type`, `problem`, `aspects`, `elevations`) |
| `total`   | How many reports were found, listed or not                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| `summary` | Counts over every report found: `reports` (the same as `total`), `reportsWithCracking`, `reportsWithCollapsing`, `avalanches`, `largestSize`, `personTriggered`, and `rose`, the number of avalanches for each `aspect` and `elevation` band. An avalanche on two aspects counts under both; one with no aspect or band counts under `unknown`. Empty cells are left out                                                                                                                                  |
| `sources` | One credit per source: `id`, `name`, `url`, `status` and `collectedAt`                                                                                                                                                                                                                                                                                                                                                                                                                                    |

`instabilitySigns` is a list of `code` and `strength`:

- `cracking` and `collapsing` (whumpfing). `strength` is CAIC's own word, such as "Moderate", or several when a report has several snowpack observations. Avalanche Canada gives none.
- `none`: the observer looked for both and saw neither. It is always alone.
- An empty list means the report says nothing about them. It doesn't mean the snow was stable.

A CAIC avalanche and the field report it was seen in are one item: the report, with the avalanche in `avalanches` and the avalanche's words after its own. They are joined by the report's ID when the answer is made. An avalanche whose report isn't stored, is hidden or is farther than 50 km away stands alone.

A source's `status`:

- `ok`: it was read in the last 30 minutes, for all the days asked for.
- `stale`: its stored reports are older than that, because it failed, was slow, or is being read right now. Or some of the days asked for are not read yet: they are in a gap, or the backfill has not reached them.
- `failed`: it was never read. An empty answer then says nothing about avalanches.

CAIC has one status for its avalanches and field reports together: `ok` only when both are. `collectedAt` is the older of the two times.

CAIC is in `sources` only for one of its readers, at a point in or near Colorado: 36.5 to 41.5 north and 101.4 to 109.7 west, a little over 50 km around the state. For any other account the answer is the same as if Medi had no CAIC records: none in `reports`, `total` or `summary`, and no credit. The answer has `Cache-Control: private, no-store`.

400 for bad coordinates or other days. 503 `store_unavailable` when Firestore can't be read.

`title`, `region` and `text` are strangers' words: show them as text, never as HTML. A point far from both Canada and Colorado gets no reports.

## Architecture

- `internal/avalanchelog`: the record, Medi's codes, and `Service`, which decides when to collect. Ports: `Source` (read by days), `PagedSource` (read by pages, in `paged.go`) and `Store`.
- `avalanchelog/avcanlog`: Avalanche Canada's reports turned into Medi's codes, over `internal/providers/avcan`. The made-up samples are in `avcanlog/avcanlogtest`, which only the tests and two test tools use.
- `avalanchelog/caiclog`: the same for CAIC, over `internal/providers/caic`. It has two feeds: the avalanches (`caiclog.go`) and the field reports (`reports.go`). Its made-up samples are in `caiclog/caiclogtest`, and `caiclog/caicfeedtest` serves them over HTTP in tests.
- `avalanchelog/firestorelog`: the store. `avalanchelog/memorylog`: the same in memory, for the `summarize` command and tests. Both pass the contract in `avalanchelogtest`.
- Readers: this route, and `avalanche.ReportsService` for `GET /avalanche/reports` and the AI summary, which takes only Avalanche Canada's reports.
- `avalanchelog.Access` goes with every read down to the store's query. Its zero value leaves CAIC out. Only this route sets it, from `isCAICReader` in `cmd/api/avalanchediscussion.go`.

## Collecting

This section is about Avalanche Canada, and the next one about CAIC. Both start the same way, and a read waits at most 10 seconds for the two together.

There is no schedule. When a read finds the source's last successful collection more than 30 minutes old, it starts one:

1. It takes a 2-minute lease on `avalancheSources/{source}`, so only one collection runs, whichever process asks.
2. It asks for the last 7 days and writes the reports that are new or changed.
3. It marks stored reports the source no longer has as removed (below).
4. It asks for two older periods of up to 31 days, and writes down how far it got after each one. The days of a gap come first. Then comes the backfill, which goes back from today until 2016-01-01.

A **gap** is the days nobody collected: when the last collection was more than 7 days ago, step 2 doesn't reach back to it. The gap starts 7 days before that last collection, because people post late, and is read from its newest day back. A gap of up to 31 days is closed in one request. If another one opens before it is closed, the two are read as one.

The read waits at most 10 seconds, then answers with what is stored. After a failure the next try is a minute later, and step 4 is skipped. An answer in which no report can be read counts as a failure. So does an older period that has reports when none of them can be stored: the backfill or gap stays at that period and asks for it again, so a period Medi reads wrongly is not lost. The log line `avalanche backfill` gives each period, whether it was in a gap, and its number of reports. To read the whole history again, for example after a wrong field name in the older shape is corrected, raise `backfillVersion` in `service.go`. The next collection then starts the backfill again from today, at the same two requests a collection, and writes each report over the stored one with the same source ID. Version 2 did this, because version 1 stored older avalanches without their elevation bands (MEDI-822). So did version 3, because version 2 stored no signs of instability (MEDI-763). The first collection reads the last two months, so an answer for 30 days has them at once.

## Collecting from CAIC

`MEDI_CAIC_COLLECT` turns it on. It is on in prod and off by default. Off means no request to CAIC; what is stored is still served to CAIC's readers. The collector doesn't know who they are, and collects the same when there are none.

A read of a point in or near Colorado, whoever asks, starts a collection when the last one is more than 30 minutes old. It has the same lease. After a failure the next try is 30 minutes later, not a minute, because CAIC prohibits robots. When the process stops in the middle, the next collection starts 30 minutes after that one did. Then:

1. It reads robots.txt on `api.avalanche.state.co.us`. It must allow both feeds.
2. It reads the first page of 100 avalanches, newest first, and then further pages until one holds a stored avalanche, at most 5 in all.
3. It does the same with the field reports, 50 a page and at most 3 pages.
4. It reads at most 3 older pages of field reports, back to 1 October of the current season.
5. It reads at most 5 older pages of avalanches, back to water year 2011, which starts in October 2010.

Requests are at least 2 seconds apart. Each page is stored, and its number written down, before the next is asked for. Only new and changed avalanches are written, by CAIC's ID, because page numbers shift as reports arrive.

- **Two places.** Each feed has its own place: the avalanches in `avalancheSources/caic`, the field reports in `avalancheSources/caicReports`. The lease and `blockedAt` are in `caic` only, for both. When one feed fails, the other is still read.
- **Going on.** The older pages start with the page the last collection stopped at, so 4 of the 5 avalanche pages and 2 of the 3 report pages are new.
- **A gap** opens when the newest pages don't reach a stored record, or a request fails before one is reached. Its pages are read before the rest of the history. Until then an answer that covers its days is `stale`.
- **An empty page** says nothing about the avalanches after it. In step 2 it ends the collection, and the next one asks for that page again. In a gap it closes the gap only when it is still empty at least a day later.
- **The end.** One empty page doesn't end the history. It does when it is still empty at least a day later. So does a page with nothing newer than water year 2011, or for the field reports nothing from this season.
- **A refusal.** On a 401, 403 or 429, or when robots.txt disallows either feed, Medi writes `blockedAt` in `avalancheSources/caic` and asks neither feed anything more until a person clears it ([runbook](../runbooks/caic-readers.md)). Its readers then get the stored avalanches, marked `stale` after 30 minutes. The Regional Discussion is read from another host and has its own one-day pause.
- **Left out:** an avalanche or field report dated more than a day ahead, without coordinates, or not approved by CAIC. A stored one that is no longer approved is hidden, like a removed report. A first page with nothing usable counts as a failure.
- **Missed:** an avalanche CAIC adds, approves or edits further back than the first page, after the backfill has passed it. One that CAIC deletes stays.

To read CAIC's whole history again, for example after a change to its code tables, raise `pagedVersion` in `paged.go`. Version 2 did this, because the avalanches stored before it don't name their field report (MEDI-763).

## Removed reports

This is about Avalanche Canada's reports. When one from the last 7 days is no longer in Avalanche Canada's answer, Medi sets `removedAt` on it and leaves it out of every route, count and AI summary. The stored record stays. If the report comes back, it shows again.

An answer that is empty, or holds an item Medi can't read, marks nothing. Neither does the backfill or a gap. A report dated on the first of the days asked for is never marked, because it isn't known whether Avalanche Canada gives all of that day. A report removed at the source after its first week is not noticed.

**Still open:** hiding instead of erasing is an interim choice. Andy will decide whether Medi should erase its copy.

## Source rules

- **Credit.** Every answer names each source with a link. Avalanche Canada's rule is a credit with a link to avalanche.ca. CAIC's credit links to its site, and each CAIC record to its original report.
- **The poster.** The username, user ID and photos are dropped as the answer is decoded, and so are the names and organization of CAIC's observer, CAIC's own comments, the route and the photos. A photo is behind the link to the original. They are never stored, logged or returned.
- **CAIC's terms** prohibit robots and reuse without permission. Andy accepted that risk for CAIC's readers only ([security](../security/caic-regional-discussion.md)).
- **Links.** The address of a single Avalanche Canada report isn't known, so `url` is the network's page. A CAIC avalanche without a usable https address links to CAIC's site.
- **The two shapes.** Reports up to about 2024 come without `date` and `avalanches`. Medi stores them with their text and no avalanche, unless they have an `observations.avalanche` part. That part gives elevation bands as a list of `btl` (below treeline), `tln` (near treeline) and `alp` (above treeline). An avalanche with two bands keeps both, so it counts under both in the rose. One item that can't be read costs only itself.
- **The day** is the one the poster typed, or the day it was posted when that is missing or in the future. CAIC gives a time, and the day is that time's in Colorado.
- **CAIC's codes.** The trigger and type are the American Avalanche Association's (SWAG): `AS` is a skier. A skier, snowboarder, snowshoer, snowmobile or person on foot is `person`. A code or problem name that isn't known is stored as `unknown` or empty, with CAIC's own word kept in `given`. HTML entities are decoded; the text can still hold `<` and is never HTML. A field report's words can be HTML, which Medi turns into plain text with line breaks.
- **CAIC's field reports.** `title` is the area the observer named and `region` is CAIC's backcountry zone, or the area when there is none. A report has CAIC's own coordinates or is left out: those of its snowpack observations aren't read, because they could give away a place CAIC hides. Someone who set off or was caught by an avalanche saw one, whatever `saw_avalanche` says.
- **Signs of instability.** Avalanche Canada's `shootingCracks` is `cracking`, `whumpfing` is `collapsing`, and `none` alone is `none`. Its `windLoading` and `newSnow` are not signs here; the [public reports section](avalanche-canada-reports.md) still shows them.

## The record

`avalancheReports/{source}_{source's ID}`. The ID of a CAIC field report is `report_` and CAIC's number, so it can't be the same as an avalanche's:

| Field                                 | Meaning                                                                                                                                                           |
| ------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `source`, `sourceId`, `url`           | Where it came from                                                                                                                                                |
| `observedOn`, `postedAt`              | The day of the observation (YYYY-MM-DD) and when it was posted                                                                                                    |
| `latitude`, `longitude`, `region`     | Where                                                                                                                                                             |
| `title`, `text`                       | The poster's plain text, cut at 1,000 and 20,000 bytes                                                                                                            |
| `activities`, `instability`           | The source's codes                                                                                                                                                |
| `sawAvalanche`                        | Whether the poster saw an avalanche                                                                                                                               |
| `caught`, `killed`                    | People, over the whole report. Absent when not given; Avalanche Canada gives no `killed`, and CAIC neither                                                        |
| `incident`                            | True when CAIC marked it as an accident or a close call. Absent otherwise                                                                                         |
| `signs[]`                             | The instability signs in Medi's codes: `code` and `strength`. Absent when the source says nothing about them                                                      |
| `weakLayers`, `approximate`           | The weak layers named, cut at 1,000 bytes; true when the source hides the exact place. Absent otherwise                                                           |
| `fieldReport`                         | On a CAIC avalanche: the `sourceId` of the report it was seen in                                                                                                  |
| `avalanches[]`                        | None, one or several, at most 20                                                                                                                                  |
| `avalanches[].destructiveSize`        | 1 to 5, such as 2.5                                                                                                                                               |
| `avalanches[].relativeSize`           | R1 to R5 as a number. Only CAIC gives it                                                                                                                          |
| `avalanches[].trigger`                | `natural`, `person`, `explosive`, `other` or `unknown`                                                                                                            |
| `avalanches[].type`                   | `slab`, `loose`, `cornice`, `glide` or empty. Avalanche Canada's comes from the problem, and CAIC's from its type code                                            |
| `avalanches[].problem`                | `stormSlab`, `windSlab`, `persistentSlab`, `deepPersistentSlab`, `wetSlab`, `looseDry`, `looseWet`, `cornice`, `glide` or empty                                   |
| `avalanches[].aspects`, `.elevations` | Compass points; `belowTreeline`, `nearTreeline`, `aboveTreeline`                                                                                                  |
| `avalanches[].given`                  | The source's own codes, each kind cut at 100 bytes                                                                                                                |
| `sourceDay`, `cellDay`                | For queries: `avcan_2026-12-24`, and the whole degrees and day, `51_-118_2026-12-24`. CAIC's starts with `caic_`, so the query for another account can't match it |
| `hash`, `collectedAt`, `removedAt`    | A hash of what the source said, when Medi last wrote it, and when the source was found to no longer have it                                                       |

`avalancheSources/{source}` holds `collectedAt`, `failedAt`, `backfilledTo`, `backfillVersion`, `gapFrom`, `gapTo`, `lease` and `leaseUntil`. CAIC's has `backfillPage`, `backfillEmptyAt` (when that page was first empty), `backfillDoneAt`, `gapPage`, `gapSince`, `gapEmptyAt` (when a page of the gap was first empty) and `blockedAt` too, and `avalancheSources/caicReports` has the same page fields for the field reports. Neither collection expires.

## Running it locally

There are five made-up reports near Rogers Pass and Whistler, in both of Avalanche Canada's shapes. Their dates move with today. To see them, sign in and open `/forecast` at 51.30, -117.52, or call the route with a test account's token.

- **The [made-up-data stack](mock-data.md)** needs no extra step. The API asks the stand-in for `api.avalanche.ca` with its real client and gets these reports.
- **The normal stack** (`docker compose up`) reads the live site. To store the made-up reports in its Firestore emulator, run this from `apps/api`:

```sh
FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099 \
  go run ./cmd/mockseed -project demo-medi -avalanche-reports
```

They count as just collected, so the API doesn't ask the live site for 30 minutes. A later read does. With no internet, the made-up reports stay and are marked `stale`. With internet, the live reports come in and the made-up ones of the last 7 days are hidden as removed; run the command again to bring them back. The command also adds the made-up-data stack's test accounts.

CAIC's made-up avalanches and field reports, near Berthoud Pass, are in the made-up-data stack only. Start it with `MEDI_CAIC_COLLECT=true` in the shell and ask as `owner@example.com`, at 39.80, -105.78.

The [browser tests](browser-tests.md) use their own stand-in API and don't reach this store.

`FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/avalanchelog/` from `apps/api` runs the store's contract and the samples against the emulator.
