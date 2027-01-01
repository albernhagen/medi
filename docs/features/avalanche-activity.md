# Avalanche activity

Medi stores the avalanches and field reports people post, in one form for every source, and answers what happened near a point over 7 or 30 days (MEDI-690, [ADR-0287](../architecture/adr/0287-stored-avalanche-reports.md)) or in a map box over any days (MEDI-692, [ADR-0338](../architecture/adr/0338-avalanche-map-from-season-lists.md)). There are two sources:

- **Avalanche Canada's** Mountain Information Network, where the public posts what it saw. Everyone signed in gets it.
- **The Colorado Avalanche Information Center (CAIC)**, whose feed lists the avalanches reported to it (MEDI-691, [ADR-0327](../architecture/adr/0327-caic-avalanches-stored-for-its-readers.md)) and the field reports people send it, with or without an avalanche (MEDI-763, [ADR-0339](../architecture/adr/0339-caic-field-reports-in-the-same-collection.md)). Only CAIC's readers get it: the accounts that may read [CAIC's Regional Discussion](caic-regional-discussion.md).

## Product

**"Recent avalanches nearby"** (MEDI-693) is a block in the Avalanche view of every US and Canadian point, under the center's words and above the public reports. It always says "reported", and it never changes or colours the danger rating.

- **The pattern in one line:** "6 avalanches reported within 31 miles in the last 7 days. Largest size 2.5. Most on north to east slopes near treeline. 2 triggered by people." A part with no data is left out. "Most" means more than half of them all, those with no slope reported included. It names the fewest aspects that hold them, at most half the compass.
- **A rose,** drawn as the forecast's problem roses are, with its counts in words beside it. An avalanche with no aspect or no elevation band isn't on it.
- **The match:** "4 of 6 match today's persistent slab problem." An avalanche matches when one of its aspects and bands is among the problem's. Only the problem with the most matches is named. The words follow the day the forecast is for ("tomorrow's", or "the forecast's" when it can't be told). There is no match line for an expired forecast, or when none matches.
- **The newest 5,** each with its size, trigger, aspect, elevation, day, distance and link. "Show all" opens the rest, at most 200. An Avalanche Canada report has no address of its own, so its link says "Source's reports page".
- **7 or 30 days:** a press loads this block alone. The page opens on 7. A range that loaded is kept until the page's data is loaded again; one that failed is asked for again on the next press.
- **See on the map** opens the [Areas map](areas-map.md) centred on the point. The avalanches are not on that map yet; its Avalanches layer will read `GET /avalanche/map`.
- **Credits** link each source. A `stale` source adds "Some reports may be missing" and when it was last read.
- **Nothing reported:** "No avalanches reported nearby in the last 7 days. Few people report here, so this does not mean none happened." A failure, and the rate limit, show the [standard states](loading-empty-error-states.md). So does an empty answer when no source was ever read.
- No reporter's title, region or text shows here. Distances are in miles, or kilometres once Medi has a units setting ([units](length-units.md)).
- An account that can't read CAIC's records sees only Avalanche Canada's, which are few in the US. The credit line names what was counted.

One in, one out: nothing goes. The public reports below have the reporters' own words, which this block leaves out, and the US link to the center's field reports leads to reports Medi may not show.

Claude can [list the avalanches near a place](claude-avalanche-tools.md). The [public reports section](avalanche-canada-reports.md) and the [AI summary](ai-summary.md) look the same, and now read stored reports. They keep working for a day when Avalanche Canada's site is down. Neither ever holds a CAIC record, and no email does.

## Near a point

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

Here CAIC has one status for its avalanches and field reports together: `ok` only when both are. `collectedAt` is the older of the two times. The map lists no field reports, so there both are those of the avalanches alone.

CAIC is in `sources` only for one of its readers, at a point in or near Colorado: 36.5 to 41.5 north and 101.4 to 109.7 west, a little over 50 km around the state. For any other account the answer is the same as if Medi had no CAIC records: none in `reports`, `total` or `summary`, and no credit. The answer has `Cache-Control: private, no-store`.

400 for bad coordinates or other days. 503 `store_unavailable` when Firestore can't be read.

`title`, `region` and `text` are strangers' words: show them as text, never as HTML. A point far from both Canada and Colorado gets no reports.

## On a map

`GET /avalanche/map?west=&south=&east=&north=&from=&to=` (signed in, under the per-user rate limit) gives the avalanches in a box from one day to another, both included. Reports without an avalanche are left out.

| Parameter                        | Meaning                                                                                                                |
| -------------------------------- | ---------------------------------------------------------------------------------------------------------------------- |
| `west`, `south`, `east`, `north` | The box in degrees, at most 60 from south to north and 120 from west to east. It can't cross the 180th meridian        |
| `from`, `to`                     | Days, YYYY-MM-DD. Any range is fine: before October 2010 there is nothing, so `from=2010-10-01` means all seasons      |
| `size`                           | Optional. The smallest destructive size, 1 to 5. An avalanche without a size is then left out                          |
| `trigger`                        | Optional. `natural`, `person`, `explosive`, `other` or `unknown`                                                       |
| `aspect`, `elevation`            | Optional. One compass point, and one band. An avalanche on two aspects matches both. `unknown` matches one without any |
| `month`                          | Optional. 1 to 12, in any year                                                                                         |

| Field        | Meaning                                                                                                                                                                                                                                        |
| ------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `grouped`    | True when more than 500 avalanches match                                                                                                                                                                                                       |
| `avalanches` | When not grouped, each one, newest first: `id`, `source`, `reportId`, `url`, `date`, `latitude`, `longitude`, `size`, `trigger`, `type`, `problem`, `aspects`, `elevations` and `text`, the report's, cut at 1,000 bytes                       |
| `groups`     | When grouped, the cells of a 16 by 16 grid over the box that have any: `count`, `largestSize`, and as `latitude` and `longitude` the average position of its avalanches                                                                        |
| `summary`    | Counts over every avalanche that matches, grouped or not: `avalanches`, `largestSize`, `personTriggered` and `rose` as above, and `months`, the count for each `month` of any year. A filter applies here too. Months without any are left out |
| `sources`    | The credits, as above, but CAIC's `status` and `collectedAt` are those of its avalanches alone. Also `stale` while a season asked for isn't listed yet (below)                                                                                 |

The same request gets the same answer for 5 minutes. A map read starts a collection when the last one is too old, like the other route, and waits at most 10 seconds for it. CAIC is in the answer only for its readers and when the box touches the area in or near Colorado. Any other account gets the same answer as if Medi had no CAIC records.

400 with a plain reason in `error` for a wrong box, day or filter. 503 `store_unavailable` when Firestore can't be read.

**Season lists.** A map answer is made from one prepared list per source and season, not from the reports, so it reads at most 536 documents ([how, and the counts](../architecture/adr/0338-avalanche-map-from-season-lists.md)). Saving or hiding a report updates its season's list. Seasons stored before MEDI-692 are listed by the next collections, about 5,000 reports each time. After a write that failed or stopped midway, every list of that source is made again, the same way. A collection that stops at another time, such as between two pages, costs no list. When CAIC isn't asked (switched off, or it refused Medi), requests still make its lists, from Firestore only, at most once every 30 minutes until all are made. To make every list again, raise `indexVersion` in `avalanchemap.go`.

## Architecture

- `internal/avalanchelog`: the record, Medi's codes, and `Service`, which decides when to collect. The map's filters, groups and counts are in `avalanchemap.go`. Ports: `Source` (read by days), `PagedSource` (read by pages, in `paged.go`) and `Store`.
- `avalanchelog/avcanlog`: Avalanche Canada's reports turned into Medi's codes, over `internal/providers/avcan`. The made-up samples are in `avcanlog/avcanlogtest`, which only the tests and two test tools use.
- `avalanchelog/caiclog`: the same for CAIC, over `internal/providers/caic`. It has two feeds: the avalanches (`caiclog.go`) and the field reports (`reports.go`). Its made-up samples are in `caiclog/caiclogtest`, and `caiclog/caicfeedtest` serves them over HTTP in tests.
- `avalanchelog/firestorelog`: the store. `avalanchelog/memorylog`: the same in memory, for the `summarize` command and tests. Both pass the contract in `avalanchelogtest`.
- The page (`apps/web/app/forecast`): `recent-avalanches.ts` has every rule and sentence (the pattern, the match, what the list says) and the port. `getAvalancheActivity` in `lib/medi-api-client.ts` checks the answer and drops the reporters' words. `recent-avalanches-slot.tsx` streams the block in on the server and waits for the avalanche forecast too, for the match. `recent-avalanches-view.tsx` is the client part with the switch, which calls the server action `recentAvalanchesAction`. `aspect-rose.tsx` draws this rose and the forecast's.
- Readers: the two routes above, Claude's `list_nearby_avalanches`, and `avalanche.ReportsService` for `GET /avalanche/reports` and the AI summary, which takes only Avalanche Canada's reports.
- `avalanchelog.Access` goes with every read down to the store's query. Its zero value leaves CAIC out. Only the two routes and Claude's [`list_nearby_avalanches`](claude-avalanche-tools.md) set it, from `isCAICReader` in `cmd/api/avalanchediscussion.go`.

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

`avalancheSources/{source}` holds `collectedAt`, `failedAt`, `backfilledTo`, `backfillVersion`, `gapFrom`, `gapTo`, `indexedTo`, `indexVersion`, `writing` (true while reports and their lists are being written), `lease` and `leaseUntil`. CAIC's has `backfillPage`, `backfillEmptyAt` (when that page was first empty), `backfillDoneAt`, `gapPage`, `gapSince`, `gapEmptyAt` (when a page of the gap was first empty) and `blockedAt` too, and `avalancheSources/caicReports` has the same page fields for the field reports.

`avalancheSeasons/{source}_{first year}`, such as `caic_2026` for October 2026 to September 2027, holds `data`, the season's list as compressed JSON, and `cut`, true when the list was too long and its oldest reports were left out. None of the three collections expires.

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

In both, the Avalanche view at 51.30, -117.52 shows "2 avalanches reported within 31 miles in the last 7 days", and 30 days adds the older ones. The made-up-data stack's check in CI looks for that line.

**For the map**, the made-up-data stack also has avalanches this season and last, from November 15 to April 30, up to 8 days ago: 4 a day from each source, in British Columbia and Alberta and in Colorado. Ask for all seasons to get groups, and for 30 days in winter to get single ones. CAIC's show for `owner@example.com` without any setting, marked `stale`.

The [browser tests](browser-tests.md) use their own stand-in API and don't reach this store.

`FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/avalanchelog/` from `apps/api` runs the store's contract and the samples against the emulator.
