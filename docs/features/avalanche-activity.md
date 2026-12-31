# Stored avalanches and field reports

Medi keeps the avalanches people report, in one record whatever the source, and answers for a point with what happened within 50 km in the last 7 or 30 days (MEDI-690). It is API only: no page shows it yet. Avalanche Canada's public reports are the first source.

## Product

- Nothing changes on screen. The forecast page's "Public reports nearby" section and the AI summary's observations read the same reports as before, now from the store. When Avalanche Canada is down they show the stored reports for up to 6 hours, where before they showed a failure. After that, or when no stored report is near, they still show a failure: "nobody posted" would be a guess.
- `GET /avalanche/activity` is for later pages: a list, a map and a rose (a compass diagram of which slopes slid).

### The record

One record per report, with every avalanche it saw inside it. A report that saw none is kept with an empty list.

| Field                                              | Meaning                                                                                                                        |
| -------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------ |
| `source`, `sourceId`, `url`                        | Where it came from (`avcan`), its id there, and a link                                                                         |
| `date`, `submittedAt`                              | The day of the observation, and when it was posted                                                                             |
| `latitude`, `longitude`, `title`, `region`, `text` | Where, and the reporter's plain text (cut at 20,000 characters)                                                                |
| `activities`, `instability`, `sawAvalanche`        | The source's own codes, for `GET /avalanche/reports`                                                                           |
| `caught`, `killed`                                 | People, over all the report's avalanches. Absent when not given; Avalanche Canada gives no number killed                       |
| `avalanches[].size`, `relativeSize`                | Destructive size 1 to 5, such as 2.5; relative size when given (Avalanche Canada gives none)                                   |
| `avalanches[].trigger`                             | `natural`, `person`, `explosive`, `other` or `unknown`                                                                         |
| `avalanches[].type`                                | `slab`, `loose`, `cornice` or `glide`, from the problem                                                                        |
| `avalanches[].aspects`, `band`                     | Compass points, and `below`, `near` or `above` treeline. `band` is empty when a report names more than one                     |
| `avalanches[].problem`                             | `storm_slab`, `wind_slab`, `persistent_slab`, `deep_persistent_slab`, `wet_slab`, `loose_dry`, `loose_wet`, `cornice`, `glide` |
| `avalanches[].given`                               | The source's own codes, so `GET /avalanche/reports` answers as before                                                          |
| `removedAt`                                        | When the source stopped listing it                                                                                             |

It never holds a username, a user id or a photo. `url` is https://avalanche.ca/min for every Avalanche Canada report, because the public address of a single one isn't known.

### Routes

Both need a sign-in and count against the per-user rate limit.

- `GET /avalanche/activity?latitude=&longitude=&days=7|30`: `reports` (newest first, at most 200), `total` (all found), `summary` and `sources`.
  - `summary` counts every report found: `avalanches`, `largestSize`, `personTriggered`, and `rose`, the count for each aspect and band. An avalanche on two aspects counts in both. An empty aspect or band means the report didn't say.
  - Each of `sources` has `id`, `name`, `url`, `collectedAt` and `status`: `ok`; `stale` when the last collection that worked is over 30 minutes old; `failed` when none ever worked.
  - 400 `invalid_request` or `invalid_point` for bad input; 503 `avalanche_activity_unavailable` when Firestore can't be read.
- `GET /avalanche/reports` keeps its answer ([avalanche-canada-reports.md](avalanche-canada-reports.md)).

### Source rules

- **Reports taken down.** When Avalanche Canada stops listing a report dated within the days Medi reads again, Medi marks it as removed. It is then in no answer, count or AI summary, but the record stays. If the source lists it again, it shows again. An empty answer, or one with an item Medi can't read, marks nothing. Nor is a report of the first day asked for marked, so Medi asks for today and the 7 days before it, and can mark reports of today and the 6 days before it. It isn't known whether Avalanche Canada includes all of that first day.
- **Still open: erase or keep.** Hiding is the project coordinator's interim choice. Andy will decide later whether a report that was taken down should be erased.
- A report taken down 7 days or more after its date isn't noticed, because Medi no longer reads those days.
- Credit every use with the source's name and link.

## Architecture

- `apps/api/internal/avalanchelog` is the domain: the record, the collecting rules, the summary counts, and two ports, `Store` and `Collector`. `avcanlog` collects Avalanche Canada and is the one place that maps its codes. `firestoreavalanches` is the store. `avalanchelogtest` is the contract that every store's tests run. The `summarize` command, which has no Firestore, uses `MemoryStore`.
- **Collecting on a read, with no scheduler.** A read that finds the last collection over 30 minutes old collects the last 7 days first, then answers. After a longer quiet spell it goes back to the last collection, at most 30 days; the days before that are a gap. Only changed reports are written. After a failure the next try waits a minute.
- **One at a time.** A run takes a 2-minute turn in a Firestore transaction. Requests in the same process wait for it; another process, such as the digest job, serves what is stored.
- **Gaps.** After more than 30 quiet days, the days between the last collection and the 30 are fetched in spans of 31 days, before any older month and within the same 2 a run. `gapFrom` and `gapTo` in the state document keep what is left.
- **Older months.** After the answer, the same run fetches up to 2 more spans of 31 days, back from the first collection to 2016-01-01 (about 60 runs in all). Progress is saved after each. In Cloud Run a process gets little CPU between requests, so a span may fail there; the next run asks for it again. The digest job waits for its spans before it ends, at most 90 seconds.
- **Two answer shapes.** Reports from about 2016 to 2024 have `datetime` and `observations` in place of `date` and `avalanches`. `avcan` decodes both into one type. One bad item drops only itself.
- **Reads.** Each request reads one state document. The reports are read again only when a collection has changed that state, so 7 days for all of Canada (about 170 documents) is read at most twice per collection.
- **Local stack.** On the Firestore emulator the reports are samples, and the live site is never asked: five in the current shape near Rogers Pass and Whistler, moved to end today, and two in the older shape. Start the stack, sign in as an invited account and call the route with `latitude=51.3&longitude=-117.52&days=7`. The samples were written by hand from the shapes in the ticket, in `avcanlog/testdata`. The field names inside the older shape's `observations.avalanche` are a guess until a live one is recorded; one Medi doesn't know is left blank.
- Decision: [ADR-0271](../architecture/adr/0271-stored-avalanche-records.md). Security: [avalanche-activity.md](../security/avalanche-activity.md).
