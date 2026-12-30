---
title: Benchmark site scores use the nightly job's larger-of-two water rule
status: proposed
date: 2026-12-30
---

# ADR-0186: Benchmark site scores use the nightly job's larger-of-two water rule

## Context

Forecast scores ([ADR-0160](0160-forecast-scores.md)) score each model's water forecast for one saved area, live, against the nearest station. A SNOTEL station's measured water there is AWDB's daily `PRCP` element; a British Columbia station's is the nightly job's rule ([ADR-0178](0178-bc-stations-in-forecast-scores-and-measured-water.md)): the larger of the gauge gain and the snow pillow gain, each the day's end-of-day reading minus the day before's, floored at 0. `measuredwater.BenchmarkSites` lists fixed places the nightly job records (now Rogers Pass), but nothing scores them. MEDI-369 asks for scores at those sites, for every model and days-ahead value, using the nightly job's rule for both networks, from the signed-in API, and a page that lists them.

## Decision

- **A route of its own.** `GET /forecast-scores/benchmark`, on the signed-in group, answers every site in one call. It takes no input: the site list is fixed in code, so a caller can't make it score an arbitrary point.
- **Same service, a second instance.** The benchmark scores are a second `forecastscore.Service` with the same station finder (nearest SNOTEL station within 25 miles, else nearest British Columbia station), the same Open-Meteo Previous Runs client and share of the budget, and the same 60-day window and minimums. Only its measured water differs. Its own cache keeps the two rules' scores for one station apart.
- **The nightly rule for both networks.** `sources.GainsWater` reads a SNOTEL station's `WTEQ` and `PREC` from the day before the window to its end, and applies `measuredwater.Gains` to each day. A British Columbia station goes through the existing `BCDailyWater`. A day with neither gain has no value and is left out of every total, as `ScoreDays` already does.
- **Site names live with the scores.** `forecastscore.BenchmarkSites` holds each site's id, name and point. A test fails when it and `measuredwater.BenchmarkSites` do not hold the same points in the same order.
- **One site failing doesn't fail the page.** Each site answers `ok`, `no_scored_days`, `no_station` or `unavailable`. A source failure or Open-Meteo's daily limit makes that site `unavailable` in a 200, and is logged with the site's id.

## Consequences

- A benchmark site costs what one saved area costs: one Previous Runs request per station a day (6-hour cache) from the scores' tenth of the budget, plus one SNOTEL data call or the shared British Columbia files. With one site, that is at most 4 requests a day.
- A station that is both a saved area's and a benchmark site's is scored twice a day, once under each rule, and its Previous Runs answer is fetched twice.
- A saved area's US scores still use `PRCP`; only the benchmark uses the larger-of-two rule for SNOTEL. The two can differ for the same station.
- "Over a season" is the 60 days ending yesterday, the window the scores already use; Previous Runs requests are capped at 70 days.

## Alternatives considered

- **Score from the stored `measuredWater` documents.** That would match the nightly job's station choice (15 miles and 1,500 ft) exactly and allow a longer season, but needs a new Firestore read port and adapter; ADR-0178 left that as a separate change.
- **Add the sites to `GET /areas/{id}/forecast-scores`.** That route is per saved area and uses `PRCP` for SNOTEL; changing its rule is out of scope.
- **Change the saved areas' rule too.** Out of scope for MEDI-369.
