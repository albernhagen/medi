# Avalanche activity

Medi stores the avalanches and field reports people post, in one form for every source, and answers what happened near a point over 7 or 30 days (MEDI-690, [ADR-0287](../architecture/adr/0287-stored-avalanche-reports.md)) or in a map box over any days (MEDI-692, [ADR-0338](../architecture/adr/0338-avalanche-map-from-season-lists.md)). There are two sources:

- **Avalanche Canada's** Mountain Information Network, where the public posts what it saw. Everyone signed in gets it.
- **The Colorado Avalanche Information Center (CAIC)**, whose feeds list the avalanches reported to it (MEDI-691, [ADR-0327](../architecture/adr/0327-caic-avalanches-stored-for-its-readers.md)) and the field reports, also those without an avalanche (MEDI-763, [ADR-0357](../architecture/adr/0357-caic-field-reports-beside-its-avalanches.md)). Only CAIC's readers get it: the accounts that may read [CAIC's Regional Discussion](caic-regional-discussion.md).

## Product

**"Recent reports nearby"** (MEDI-693, MEDI-764) is the last block in the Avalanche view of every US and Canadian point, under the center's words: the avalanches, then the field reports. Its sentences about avalanches say "reported", and it never changes or colours the danger rating.

- **The pattern in one line:** "6 avalanches reported within 31 miles in the last 7 days. Largest size 2.5. Most on north to east slopes near treeline. 2 triggered by people." A part with no data is left out. "Most" means more than half of them all, those with no slope reported included. It names the fewest aspects that hold them, at most half the compass.
- **A rose,** drawn as the forecast's problem roses are, with its counts in words beside it. An avalanche with no aspect or no elevation band isn't on it.
- **The match:** "4 of 6 match today's persistent slab problem." An avalanche matches when one of its aspects and bands is among the problem's. Only the problem with the most matches is named. The words follow the day the forecast is for ("tomorrow's", or "the forecast's" when it can't be told). There is no match line for an expired forecast, or when none matches.
- **Field reports in one sentence,** after the match line: "8 field reports within 31 miles in the last 7 days. 3 noted cracking and 2 noted collapsing." A count of zero is left out. With neither it says "None noted cracking or collapsing."
- **The newest 5 avalanches,** each with its size, trigger, aspect, elevation, day, distance and link. "Show all" opens the rest, at most 200. An Avalanche Canada report has no address of its own, so its link says "Source's reports page".
- **The "Field reports" list,** under the avalanches, the newest 5, then "Show all". Each report has its day and distance ("location approximate" when the source hides the place), title and zone, "Avalanche seen" or "No avalanche reported", signs of instability in words with CAIC's strength ("Cracking (Moderate)"), the first lines of its text with "Show more", and a link to the original. Both "Show" controls work without JavaScript.
- **An avalanche without a field report** (MEDI-937) is in the avalanche list and on the rose only, not in this list or its sentence. Which entries are [field reports](#what-counts-as-a-field-report) is the API's rule, which the page applies to the entries it gets.
- **In Canada** the list is also where [Avalanche Canada's public reports](avalanche-canada-reports.md) show, each once, with the activities, every sign and each avalanche's details.
- **7 or 30 days,** for both lists: a press loads this block alone. The page opens on 7. A range that loaded is kept until the page's data is loaded again; one that failed is asked for again on the next press.
- **See on the map** opens the area's [Maps tab](area-maps.md#reported-avalanches) with its Avalanches switch on (MEDI-812). That map and the [Areas map](areas-map.md) read `GET /avalanche/map` (MEDI-695).
- **When each source was last read:** "Avalanche Canada Mountain Information Network reports read Thu, Dec 31, 5:10 AM MST (3 hours ago)." Medi reads each source once a day, so a new report can take a day to show. A `stale` source adds "Some reports may be missing" in front, and after 26 hours the line starts with "Old:" ([freshness](forecast-freshness.md)). The area's Maps tab has the same lines. So has the Areas map, in the viewer's time zone. Claude is told to say the time.
- **Credits** link each source.
- **Nothing reported:** "No avalanches reported nearby in the last 7 days. Few people report here, so this does not mean none happened." and "No field reports nearby in the last 7 days." A failure, and the rate limit, show the [standard states](loading-empty-error-states.md). So does an empty answer when no source was ever read.
- Titles, zones and texts are strangers' words: plain text, never HTML. Weak layers don't show: the API has them, and no page shows them yet. Distances are in miles, or kilometres once Medi has a units setting ([units](length-units.md)).
- Which sources appear is the API's choice, never the page's. An account that can't read CAIC's records sees only Avalanche Canada's, which are few in the US. The credit line names what was counted.

One in, one out: the "Public reports nearby" section goes; its reports are in this list (MEDI-764). The US link to the center's field reports stays, because it leads to reports Medi may not show.

Claude can [list the avalanches near a place](claude-avalanche-tools.md). The [public reports](avalanche-canada-reports.md) and the [AI summary](ai-summary.md) read the stored reports too. They keep working for 26 hours after the last collection. Neither ever holds a CAIC record, and no email does.

## Near a point

`GET /avalanche/activity?latitude=&longitude=&days=7|30` (signed in, under the per-user rate limit) looks within 50 km of the point. The days are UTC dates.

| Field     | Meaning                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `reports` | At most 200, newest first. When more are found, the oldest without an avalanche are left out first. Each has `source`, `id`, `url`, `date`, `latitude`, `longitude`, `approximateLocation` (true when the source hides the exact place), `distanceMiles`, `title`, `region`, `text`, `instability` (below), `weakLayers` (the observer's words, from CAIC only), `sawAvalanche`, `caught`, `killed`, `incident` (true when CAIC marked it as an accident or a close call, or its observer was caught) and `avalanches` (`size`, `relativeSize`, `trigger`, `type`, `problem`, `aspects`, `elevations`) |
| `total`   | How many reports were found, listed or not                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                             |
| `summary` | Counts over every report found: `avalanches`, `largestSize`, `personTriggered`, and `rose`, the number of avalanches for each `aspect` and `elevation` band. An avalanche on two aspects counts under both; one with no aspect or band counts under `unknown`. Empty cells are left out. Also `reports`, `reportsWithCracking` and `reportsWithCollapsing`, which count [field reports](#what-counts-as-a-field-report) only, so `reports` can be less than `total`                                                                                                                                    |
| `sources` | One credit per source: `id`, `name`, `url`, `status` and `collectedAt`                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                 |

`instability` is a list of `sign` and `strength`. An empty list means that nobody said. The signs are the same for every source:

| `sign`       | Meaning                                      | Avalanche Canada's code | CAIC's field                                |
| ------------ | -------------------------------------------- | ----------------------- | ------------------------------------------- |
| `cracking`   | Cracks shoot through the snow                | `shootingCracks`        | `cracking`, with a word other than "None"   |
| `collapsing` | The snowpack settles, often with a "whumpf"  | `whumpfing`             | `collapsing`, with a word other than "None" |
| `none`       | The observer looked for both and saw neither | `none`, on its own      | "None" for both                             |

`strength` is CAIC's own word, such as "Moderate" or "Rumbling". Avalanche Canada gives none. Its other two codes, `windLoading` and `newSnow`, are about the weather and give no sign.

A CAIC field report holds its avalanches, so an event is listed once. CAIC publishes the two apart, and Medi keeps them apart and puts them together when it answers. The observer's words about the avalanche then follow the report's. An avalanche whose field report isn't stored, is more than 50 km away or is from before the days asked for is listed by itself.

A source's `status`:

- `ok`: it was read in the last 26 hours, for all the days asked for.
- `stale`: its stored reports are older than that, because today's tries failed. Or some of the days asked for are not read yet: they are in a gap, or the backfill has not reached them. For CAIC this also covers its field reports.
- `failed`: it was never read, for CAIC its avalanches. An empty answer then says nothing about avalanches.

CAIC is in `sources` only for one of its readers, at a point in or near Colorado: 36.5 to 41.5 north and 101.4 to 109.7 west, a little over 50 km around the state. For any other account the answer is the same as if Medi had no CAIC records: none in `reports`, `total` or `summary`, and no credit. The answer has `Cache-Control: private, no-store`.

400 for bad coordinates or other days. 503 `store_unavailable` when Firestore can't be read.

`title`, `region`, `text`, `weakLayers` and `strength` are strangers' words: show them as text, never as HTML. A point far from both Canada and Colorado gets no reports.

### What counts as a field report

Every entry of Avalanche Canada's does. A CAIC entry does only when it comes from CAIC's field reports (its `id` starts with `report-`). An avalanche listed by itself is only an avalanche, also when it has the observer's comment in `text`. The page's block then doesn't show that comment; this route, the map and Claude's tool still give it.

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
| `sources`    | The credits, as above. Also `stale` while a season asked for isn't listed yet (below)                                                                                                                                                          |

The same request gets the same answer for 5 minutes. Like the other route, it reads the store alone and never asks a source. CAIC is in the answer only for its readers and when the box touches the area in or near Colorado. Any other account gets the same answer as if Medi had no CAIC records.

400 with a plain reason in `error` for a wrong box, day or filter. 503 `store_unavailable` when Firestore can't be read.

**Season lists.** A map answer is made from one prepared list per source and season, not from the reports, so it reads at most 536 documents ([how, and the counts](../architecture/adr/0338-avalanche-map-from-season-lists.md)). Saving or hiding a report updates its season's list. Seasons stored before MEDI-692 are listed by the next collections, about 5,000 reports each time. After a write that failed or stopped midway, every list of that source is made again, the same way. A collection that stops at another time, such as between two pages, costs no list. Every run of the alerts job in which a source isn't due, is switched off or has refused Medi makes more of its missing lists, from Firestore only, until all are made. To make every list again, raise `indexVersion` in `avalanchemap.go`.

## Architecture

- `internal/avalanchelog`: the record and Medi's codes. `Service` (`service.go`) answers from the store. It gets a `Publisher` for each source: its name, its area and what turns stored codes into words, and no client. `Collector` (`collector.go`) asks the sources and fills the store; only the `alerts` command builds one, and a test checks that. The map's filters, groups and counts are in `avalanchemap.go`. Ports: `Source` (read by days), `PagedSource` (read by pages, in `paged.go`) and `Store`.
- `internal/readschedule`: when each source is read. One table, and pure functions over the clock and what is remembered.
- `avalanchelog/avcanlog`: Avalanche Canada's reports turned into Medi's codes, over `internal/providers/avcan`. The made-up samples are in `avcanlog/avcanlogtest`, which only the tests and two test tools use.
- `avalanchelog/caiclog`: the same for CAIC, over `internal/providers/caic`. `reports.go` has the field reports. Its made-up samples are in `caiclog/caiclogtest`, and `caiclog/caicfeedtest` serves them over HTTP in tests.
- `avalanchelog/firestorelog`: the store. `avalanchelog/memorylog`: the same in memory, for tests. Both pass the contract in `avalanchelogtest`.
- The page (`apps/web/app/forecast`): `recent-avalanches.ts` has every rule and sentence (the pattern, the match, what the lists say) and the port. `getAvalancheActivity` in `lib/medi-api-client.ts` checks the answer and cuts the reporters' words to a length. `recent-avalanches-slot.tsx` streams the block in on the server and waits for the avalanche forecast too, for the match, and on a Canadian page for `GET /avalanche/reports`, whose details replace the activity answer's for the same report ID. That answer covers 7 days, so an older report in the 30-day list has no activities. If the activity route fails, the 7-day public reports still list. `recent-avalanches-view.tsx` is the client part with the switch, which calls the server action `recentAvalanchesAction`. `aspect-rose.tsx` draws this rose and the forecast's.
- `cmd/alerts` runs the collector after its alerts.
- Readers: the two routes above, Claude's `list_nearby_avalanches`, and `avalanche.ReportsService` for `GET /avalanche/reports` and the AI summary, which takes only Avalanche Canada's reports.
- `avalanchelog.Access` goes with every read down to the store's query. Its zero value leaves CAIC out. Only the two routes and Claude's [`list_nearby_avalanches`](claude-avalanche-tools.md) set it, from `isCAICReader` in `cmd/api/avalanchediscussion.go`.

## Collecting

**Reads never collect** (MEDI-913, [ADR-0939](../architecture/adr/0939-avalanche-reports-are-collected-once-a-day.md)). The pages, the map, Claude, the AI summary and the email answer from Firestore. The [alerts job](avalanche-alerts.md), which runs at 10 and 40 minutes past each hour, collects once its alerts are sent:

- **The schedule** is the table in `apps/api/internal/readschedule/readschedule.go`, one line for each thing Medi reads. Both sources' reports are first tried at 5:10 AM in Denver, before the 6 AM email, and read once a day.
- **If it fails,** the next run tries again, at most 3 tries a day, and then waits for the next day. Tries also count when the process dies, and one that dies before the newest reports are in (for CAIC, of both feeds) is a failed try. When only one of CAIC's two feeds fails, the collection counts as failed and both are read again.
- **If no run started at 5:10,** a later one that day makes up for it.
- **Time.** All collections of a run have 2 minutes, inside the job's 4. They can't delay an alert or change the job's exit code. When the alerts took all 4 minutes, nothing is asked, and it isn't a try.

**To tune a source,** change its line in the table: `Windows` has the first and last try (several are allowed), `Issued` in a window asks for an issue newer than a time of day, and `MostTries` is the most a day. No other source changes. Keep `FreshFor` in `service.go` and `reports` in `apps/web/app/forecast/freshness.ts` at the longest time between two reads and 2 hours more.

This section is about Avalanche Canada, and the next one about CAIC. One collection of Avalanche Canada's:

1. It takes a 2-minute lease on `avalancheSources/{source}`, so only one collection runs at a time, and writes down the try.
2. It asks for the last 7 days and writes the reports that are new or changed.
3. It marks stored reports the source no longer has as removed (below).
4. It asks for two older periods of up to 31 days, and writes down how far it got after each one. The days of a gap come first. Then comes the backfill, which goes back from today until 2016-01-01.

A **gap** is the days nobody collected: when the last collection was more than 7 days ago, step 2 doesn't reach back to it. The gap starts 7 days before that last collection, because people post late, and is read from its newest day back. A gap of up to 31 days is closed in one request. If another one opens before it is closed, the two are read as one.

After a failure step 4 is skipped. An answer in which no report can be read counts as a failure. So does an older period that has reports when none of them can be stored: the backfill or gap stays at that period and asks for it again, so a period Medi reads wrongly is not lost. The log line `avalanche backfill` gives each period, whether it was in a gap, and its number of reports. To read the whole history again, for example after a wrong field name in the older shape is corrected, raise `backfillVersion` in `collector.go`. The next collection then starts the backfill again from today, at the same two requests a collection, and writes each report over the stored one with the same source ID. Version 2 did this, because version 1 stored older avalanches without their elevation bands (MEDI-822).

## Collecting from CAIC

`MEDI_CAIC_COLLECT=false` on the alerts job turns it off, for avalanches and field reports together. Without the setting it is on for a real project and off for a `demo-` one. A value that isn't yes or no turns it off. Off means no request to CAIC; what is stored is still served to CAIC's readers. The collector doesn't know who they are, and collects the same when there are none.

CAIC prohibits robots, so Medi asks as little as it can: one collection a day of at most 16 pages and robots.txt, on the schedule above and under the same kind of lease. Then:

1. It reads robots.txt on `api.avalanche.state.co.us`. It must allow both feeds.
2. It reads the avalanches' first page of 100, newest first, and then further pages until one holds a stored avalanche, at most 5 in all.
3. It reads the field reports' first page of 50, and further pages in the same way, at most 3 in all.
4. It reads at most 3 older pages of field reports, back to 1 October of the current season.
5. It reads at most 5 older pages of avalanches, back to water year 2011, which starts in October 2010.

Each feed has its own place, and one that fails leaves the other. The rest of this section is about both. Where it says avalanche, read field report too.

Requests are at least 2 seconds apart. Each page is stored, and its number written down, before the next is asked for. Only new and changed avalanches are written, by CAIC's ID, because page numbers shift as reports arrive.

- **Going on.** The older pages start with the page the last collection stopped at, so 4 of the 5 are new, and 2 of the 3 for field reports. At one collection a day, 10,000 avalanches take about 25 days. The log line `avalanche backfill` gives the page reached.
- **A gap** opens when the newest pages don't reach a stored avalanche, or a request fails before one is reached. Its pages are read before the rest of the history. Until then an answer that covers its days is `stale`.
- **An empty page** says nothing about the avalanches after it. In steps 2 and 3 it ends the reading of that feed, and the next collection asks for that page again. In a gap it closes the gap only when it is still empty in the next day's collection (20 hours later or more).
- **The end.** One empty page doesn't end the history. It does when it is still empty the next day. So does a page with nothing newer than water year 2011, or for field reports with nothing from this season. Field reports of the last season stay stored.
- **A refusal.** On a 401, 403 or 429 from either feed, or when robots.txt disallows one of them, Medi writes `blockedAt` in `avalancheSources/caic` and asks both feeds nothing more until a person clears it ([runbook](../runbooks/caic-readers.md)). Its readers then get the stored avalanches, marked `stale` after 26 hours. The Regional Discussion is read from another host and has its own one-day pause.
- **Left out:** an avalanche or field report dated more than a day ahead, without coordinates, or not approved by CAIC. A stored one that is no longer approved is hidden, like a removed report. A first page with nothing usable counts as a failure.
- **Missed:** an avalanche CAIC adds, approves or edits further back than the first page, after the backfill has passed it. One that CAIC deletes stays.

To read CAIC's whole history again, for example after a change to its code tables, delete the fields `backfillPage`, `backfillEmptyAt` and `backfillDoneAt` of `avalancheSources/caic` in Firestore, or of `avalancheSources/caic_reports` for this season's field reports.

## Removed reports

This is about Avalanche Canada's reports. When one from the last 7 days is no longer in Avalanche Canada's answer, Medi sets `removedAt` on it and leaves it out of every route, count and AI summary. The stored record stays. If the report comes back, it shows again.

An answer that is empty, or holds an item Medi can't read, marks nothing. Neither does the backfill or a gap. A report dated on the first of the days asked for is never marked, because it isn't known whether Avalanche Canada gives all of that day. A report removed at the source after its first week is not noticed.

**Still open:** hiding instead of erasing is an interim choice. Andy will decide whether Medi should erase its copy.

## Source rules

- **Credit.** Every answer names each source with a link. Avalanche Canada's rule is a credit with a link to avalanche.ca. CAIC's credit links to its site, and each CAIC avalanche to its original report.
- **The poster.** The username, user ID and photos are dropped as the answer is decoded, and so are the names of CAIC's observer, their organization and route, CAIC's staff comments and its photos. They are never stored, logged or returned.
- **CAIC's terms** prohibit robots and reuse without permission. Andy accepted that risk for CAIC's readers only ([security](../security/caic-regional-discussion.md)).
- **Links.** The address of a single Avalanche Canada report isn't known, so `url` is the network's page. A CAIC avalanche without a usable https address links to CAIC's site.
- **The two shapes.** Reports up to about 2024 come without `date` and `avalanches`. Medi stores them with their text and no avalanche, unless they have an `observations.avalanche` part. That part gives elevation bands as a list of `btl` (below treeline), `tln` (near treeline) and `alp` (above treeline). An avalanche with two bands keeps both, so it counts under both in the rose. One item that can't be read costs only itself.
- **The day** is the one the poster typed, or the day it was posted when that is missing or in the future. CAIC gives a time, and the day is that time's in Colorado.
- **CAIC's codes.** The trigger and type are the American Avalanche Association's (SWAG): `AS` is a skier. A skier, snowboarder, snowshoer, snowmobile or person on foot is `person`. A code or problem name that isn't known is stored as `unknown` or empty, with CAIC's own word kept in `given`. HTML entities are decoded; the text can still hold `<` and is never HTML. A field report's words can be HTML: they become plain text with line breaks. Its `title` is the area the observer named, and its `region` is CAIC's zone, such as "Front Range".

## The record

`avalancheReports/{source}_{source's ID}`:

| Field                                 | Meaning                                                                                                                                                                                                                                                                                                  |
| ------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `source`, `sourceId`, `url`           | Where it came from                                                                                                                                                                                                                                                                                       |
| `observedOn`, `postedAt`              | The day of the observation (YYYY-MM-DD) and when it was posted                                                                                                                                                                                                                                           |
| `latitude`, `longitude`, `region`     | Where                                                                                                                                                                                                                                                                                                    |
| `title`, `text`                       | The poster's plain text, cut at 1,000 and 20,000 bytes                                                                                                                                                                                                                                                   |
| `activities`, `instability`           | The source's codes. Empty for CAIC                                                                                                                                                                                                                                                                       |
| `sawAvalanche`                        | Whether the poster saw an avalanche                                                                                                                                                                                                                                                                      |
| `caught`, `killed`                    | People, over the whole report. Absent when not given; Avalanche Canada gives no `killed`, and CAIC neither                                                                                                                                                                                               |
| `incident`                            | True when CAIC marked it as an accident or a close call, or its observer was caught. Absent otherwise                                                                                                                                                                                                    |
| `reportId`                            | CAIC only: the `sourceId` of the field report an avalanche belongs to. A field report has its own, which is `report-` and CAIC's ID. Absent on avalanches stored before MEDI-763, which are matched by `url` until [read again](../runbooks/caic-readers.md#link-avalanches-stored-before-field-reports) |
| `signs[]`                             | CAIC only: `code` and `strength`, as `instability` above. Avalanche Canada's are made from its codes when a report is read                                                                                                                                                                               |
| `weakLayers`                          | CAIC only: the observer's words, cut at 2,000 bytes                                                                                                                                                                                                                                                      |
| `approximateLocation`                 | True when CAIC hides the exact place. Absent otherwise                                                                                                                                                                                                                                                   |
| `avalanches[]`                        | None, one or several, at most 20                                                                                                                                                                                                                                                                         |
| `avalanches[].destructiveSize`        | 1 to 5, such as 2.5                                                                                                                                                                                                                                                                                      |
| `avalanches[].relativeSize`           | R1 to R5 as a number. Only CAIC gives it                                                                                                                                                                                                                                                                 |
| `avalanches[].trigger`                | `natural`, `person`, `explosive`, `other` or `unknown`                                                                                                                                                                                                                                                   |
| `avalanches[].type`                   | `slab`, `loose`, `cornice`, `glide` or empty. Avalanche Canada's comes from the problem, and CAIC's from its type code                                                                                                                                                                                   |
| `avalanches[].problem`                | `stormSlab`, `windSlab`, `persistentSlab`, `deepPersistentSlab`, `wetSlab`, `looseDry`, `looseWet`, `cornice`, `glide` or empty                                                                                                                                                                          |
| `avalanches[].aspects`, `.elevations` | Compass points; `belowTreeline`, `nearTreeline`, `aboveTreeline`                                                                                                                                                                                                                                         |
| `avalanches[].given`                  | The source's own codes, each kind cut at 100 bytes                                                                                                                                                                                                                                                       |
| `sourceDay`, `cellDay`                | For queries: `avcan_2026-12-24`, and the whole degrees and day, `51_-118_2026-12-24`. CAIC's starts with `caic_`, so the query for another account can't match it                                                                                                                                        |
| `hash`, `collectedAt`, `removedAt`    | A hash of what the source said, when Medi last wrote it, and when the source was found to no longer have it                                                                                                                                                                                              |

`avalancheSources/{source}` holds `collectedAt`, `failedAt`, `backfilledTo`, `backfillVersion`, `gapFrom`, `gapTo`, `indexedTo`, `indexVersion`, `writing` (true while reports and their lists are being written), `triedAt` and `tries` (when the last collection started, and how many had that day), `lease` and `leaseUntil`. CAIC's has `backfillPage`, `backfillEmptyAt` (when that page was first empty), `backfillDoneAt`, `gapPage`, `gapSince`, `gapEmptyAt` (when a page of the gap was first empty) and `blockedAt` too. `avalancheSources/caic_reports` holds the same fields for the place in the field reports. Its lease is the one of `caic`, which alone decides when to collect, and it never has `blockedAt` or `tries`.

`avalancheSeasons/{source}_{first year}`, such as `caic_2026` for October 2026 to September 2027, holds `data`, the season's list as compressed JSON, and `cut`, true when the list was too long and its oldest reports were left out. None of the three collections expires.

## Running it locally

There are five made-up reports near Rogers Pass and Whistler, in both of Avalanche Canada's shapes. Their dates move with today. To see them, sign in and open `/forecast` at 51.30, -117.52, or call the route with a test account's token.

- **The [made-up-data stack](mock-data.md)** needs no extra step: `mockseed` stores them at each start, as just collected.
- **The normal stack** (`docker compose up`) has no reports until something stores them. To store the made-up reports in its Firestore emulator, run this from `apps/api`:

```sh
FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099 \
  go run ./cmd/mockseed -project demo-medi -avalanche-reports
```

They count as just collected, and are marked `stale` after 26 hours. The command also adds the made-up-data stack's test accounts.

**To run one collection now,** whatever the schedule says, use `-collect-reports` on the `alerts` command. It sends no alert and works only with a `demo-` project. In the made-up-data stack, from the repository root, this reads both stand-ins:

```sh
docker compose -f compose.yaml -f compose.mock.yaml run --rm --no-deps -e MEDI_CAIC_COLLECT=true \
  --entrypoint /app/alerts digest-cron -project demo-medi -collect-reports
```

In the normal stack, the same command without `-f compose.mock.yaml` and without `-e MEDI_CAIC_COLLECT=true` reads Avalanche Canada's live site. The made-up reports of the last 7 days are then hidden as removed; run `mockseed` again to bring them back. Don't set `MEDI_CAIC_COLLECT=true` there: it reads CAIC's live feeds.

CAIC's made-up avalanches and field reports, near Berthoud Pass, are in the made-up-data stack only. Run the collection above and ask as `owner@example.com`, at 39.80, -105.78.

In both, the Avalanche view at 51.30, -117.52 shows "2 avalanches reported within 31 miles in the last 7 days", and 30 days adds the older ones. The made-up-data stack's check in CI looks for that line.

**For the map**, the made-up-data stack also has avalanches this season and last, from November 15 to April 30, up to 8 days ago: 4 a day from each source, in British Columbia and Alberta and in Colorado. To see them, sign in, open Areas and turn on Avalanches: all seasons gives numbered circles, and 30 days in winter gives single dots. CAIC's show for `owner@example.com`, marked `stale` until a collection.

The [browser tests](browser-tests.md) use their own stand-in API and don't reach this store.

`FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/avalanchelog/` from `apps/api` runs the store's contract and the samples against the emulator.
