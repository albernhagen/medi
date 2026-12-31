---
title: Fill in the season's US avalanche forecasts center by center, with problems only near saved areas
status: proposed
date: 2026-12-31
---

# ADR-0320: Fill in the season's US avalanche forecasts center by center, with problems only near saved areas

## Context

The nightly avalanche record ([ADR-0246](0246-save-avalanche-forecasts-each-night.md)) starts on the first morning it ran. Canada's earlier days are filled in from dated answers, one call a day with everything in it ([ADR-0286](0286-canadian-avalanche-backfill.md)). That ADR expected the US to use the same code with another adapter.

avalanche.org doesn't fit that. It answers one center at a time, for a range of days, and its list has no avalanche problems: those cost one call for each forecast. A week of Colorado alone is 57 to 102 forecasts. Reading the problems of every forecast since October 1 would be thousands of calls.

## Decision

- **A second backfill, `USBackfill`, in the same package** (`internal/avalanchehistory`), over the same ports, record mapping and store as the nightly run. The `digest` command's avalanche history step runs it last, after Canada's.
- **Center by center, each with its own progress document**, `avalancheBackfills/US_{center}`. It holds the next day and the last one, as Canada's does, and the day a forecast's problems first could not be read in the current week. A center that fails is logged and the others go on.
- **A list covers 7 days, as the nightly run's does, and settles 6 of them.** The first day is there for forecasts issued the evening before. The feed was checked with 7-day ranges, and one day answered nothing, so the range never gets shorter.
- **At most 40 calls a run**, half a second apart, in at most a minute.
- **Problems are read only for a forecast that covers a zone with a saved area.** Every zone on that forecast gets them, because they come with the same call, also when a run stops after storing only some of its zones. The other records have `problemsSkipped: true`, so that "not read" can't pass for "none". `GET /history` gives `null` for them, and the season figures and the AI summary count such a day as one with no stored forecast.
- **Colorado's map merges its small areas under the ID of one of them.** So a saved area there stands for every zone on that ID's newest forecast. The point is in one of them, and nothing says which.
- **A zone and day that has any record is left alone.** The nightly run may have stored an earlier issue than the one the feed lists now. A second record, without problems, would hide the first one's.
- **The saved areas must all be readable.** If one person's can't be read, the backfill waits for the next run: a record is never changed, so its problems could not be added later.
- **It uses what the nightly run just read:** the zone map and each center's newest forecasts. A center whose nightly list failed waits, and a 403 or 429 in the nightly part means no backfill in that run.
- **A forecast whose problems can't be read holds up its week for 14 days** from the first such failure in that week. Then it is stored without them. The date is cleared when the week is done, so one failed call weeks later is tried again. Else one broken forecast would keep the center's later weeks away for good.

## Consequences

- About 450 list calls to avalanche.org, once (28 centers, 16 lists each), plus one for each forecast near a saved area. A morning has 9 runs, so at most 360 calls. It should take about a week of mornings.
- An area saved after a week was filled in has that week's danger but not its problems.
- A list that never answers holds up that center's later weeks, with one call a run. The log names the center.
- After it finishes it costs one Firestore read for each center in each run, and no call. It can be removed once the season is over.
- The backfilled days are stored but `GET /history` doesn't show them, because it needs a zone map for each day ([ADR-0290](0290-area-history-route.md)) and past days have none.

## Options not taken

- **Extending Canada's `Backfill`:** its unit is a day in one call. A week of one center, with a varying number of calls inside, shares only the progress document.
- **One progress document for the US:** one failing center would hold up the other 27.
- **Problems for every zone:** thousands of calls for zones nobody has saved.
- **A package under `internal/digest`,** as the ticket suggests: it would need its own copy of the record, the store and the call limits.
- **Longer lists:** fewer calls, but only 7-day ranges were checked.
