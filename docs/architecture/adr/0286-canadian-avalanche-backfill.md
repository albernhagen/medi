---
title: Fill in the season's Canadian avalanche forecasts from Avalanche Canada's dated answers
status: proposed
date: 2026-12-31
---

# ADR-0286: Fill in the season's Canadian avalanche forecasts from Avalanche Canada's dated answers

## Context

The nightly avalanche record ([ADR-0246](0246-save-avalanche-forecasts-each-night.md)) starts on the first morning it ran. The History view (MEDI-673) should open with the whole season, from October 1.

ADR-0246 says Avalanche Canada publishes only its current forecasts. That is wrong: its forecast list takes a `date` and answers with every forecast valid at that time, problems included. The option is not documented. The ticket (MEDI-680) checked it on 2026-12-30, back to December 2022.

## Decision

- **The avalanche history step of the `digest` command also runs a backfill**, after its nightly work and inside its 3 minutes. It asks for one past day per call, oldest first, and stores the answer as the same records in `avalancheForecasts`.
- **Each day is asked for at 20:00 UTC**: noon in British Columbia, 16:30 in Newfoundland, when the day's own forecasts are in effect.
- **At most 10 days a run**, one second apart, in at most a minute. The morning's 9 runs cover 90 days, so about 92 days take two mornings.
- **One new Firestore document, `avalancheBackfills/CA`**, holds the next day to ask for and the last one. Days with no forecast leave no record, so the records alone can't say where to go on.
- **The last day is the day before the backfill's first run**, fixed when the first day is saved. The nightly run saves each day from then on, and has read that first day's forecasts before the backfill starts.
- **A day counts as done only when all its records are stored.** Any failure stops the run there, and the next run asks for that day again. A 403 or 429 does the same. If the nightly call to Avalanche Canada failed or was refused, the backfill doesn't start in that run.
- **Records are only created.** One that the nightly run wrote is never changed.
- **An answer with a forecast issued after the time asked for is an error.** If the date were ignored, every past day would answer with today's forecasts and the backfill would end with nothing.
- **The code takes any country**: `Backfill` has a country, a `Past` port that gives a day's forecasts, and its own progress document. The US backfill needs a `Past` adapter over avalanche.org.

## Consequences

- About 92 calls to Avalanche Canada and at most 2,300 small documents, once.
- A forecast issued and replaced between two days' 20:00 UTC is not seen.
- A day the source can never answer holds up the days after it, with one call a run. The log names the day.
- After it finishes, the backfill costs one Firestore read a run. It can be removed once the season is over.

## Options not taken

- **A separate command or job**: needs a person to run it or a new schedule in Terraform.
- **No stored progress, working it out from the records**: a day without forecasts looks the same as a day not asked for, so each run would ask for those days again.
- **Skipping a day that fails**: leaves a hole nobody notices.
- **Looking up the first nightly record to find the last day**: one more query, to save a few calls whose records already exist.
