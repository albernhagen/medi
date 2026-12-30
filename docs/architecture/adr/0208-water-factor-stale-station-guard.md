---
title: Keep a water factor at most 30 days after its last scored day when no location has fresh scores
status: proposed; its removal of every factor on an empty scores list superseded by ADR-0209
date: 2026-12-30
---

# ADR-0208: Keep a water factor at most 30 days after its last scored day when no location has fresh scores

Supersedes the "Stalled scores keep the factors" rule of [ADR-0181](0181-water-factor-per-area-and-model.md). The rest of ADR-0181 stands.

## Context

The water-factor run stores, for each saved location and weather model, how much more or less water the nearby station measured than the model forecast. It removes factors that no longer qualify. ADR-0181 made one exception: when no location qualifies and some scores are more than 3 days old, it keeps everything and reports an error, because the nightly scores job has likely stopped.

A station that stopped reporting can look the same. If a person's only saved location has scores whose last day no longer moves, every run keeps the factor and reports an error, forever. The rule also didn't say what happens when one location is fresh and another is old.

## Decision

- **Fresh scores mean the job is running.** Scores are fresh when the location has a station and their last day is at most 3 days before the run's UTC date. They count even when they give no factor, because no model qualifies or the period is too short or too long. When any location has fresh scores, a location with older scores loses its factor in that run. There is no waiting period: the old scores are that location's own problem.
- **With no fresh scores, keep each factor for at most 30 days.** The run keeps the stored factors and returns `ErrNoScoresQualify` while at least one location's last scored day is 4 to 30 days old. A location whose last scored day is more than 30 days old loses its factor even then, and even if it is the only saved location. The other stored factors stay.
- **After that, the error stops.** When no location's last scored day is 4 to 30 days old, every stored factor that doesn't qualify is removed and the run succeeds. As before, no scores at all or only "no station" answers also remove the factors.
- **The age comes from the scores' last day.** Nothing new is stored, and the `Scores` and `Store` ports don't change.

Why 30 days: it leaves a month to notice and repair a stopped job. The nightly scores cover 60 days, so at 30 days half of the days behind a factor are still within the last 60. Beyond that the factor describes mostly older weather.

## Consequences

- A dead station's factor lasts at most 30 days after its last scored day, with 27 nightly errors (days 4 to 30). When another location is fresh, it lasts 3 days.
- A nightly job stopped for more than 30 days loses its factors. The first good run after the repair works them out again from the scores. The run then no longer reports the stop, so the 27 days of errors before it are the warning.
- `ErrNoScoresQualify` no longer means nothing was written: the run may have removed expired factors, and its report says how many.
- Today's scores (`forecastscore.Service`) always end on the station's yesterday, even when the station is silent. There a dead station shows up as fresh scores with too few measured days, and loses its factor once fewer than 20 of the 60 days have a reading. The 30-day limit covers scores that are stored and stop moving, which the nightly job's adapter (MEDI-336, not merged) may return.

## Alternatives considered

- **Keep a dead station's factor forever.** The error never clears, so a real stop goes unnoticed, and the factor describes a past season.
- **Give a stale location 30 days even when another is fresh.** The job is known to be running, so there is no reason to doubt that the location's own scores stopped.
- **Remove at once when a single location is stale.** With one saved location, a dead station and a stopped job can't be told apart, so one failed week would clear a good factor.
- **Store when each location was last fresh.** It needs a new field and a port change to learn what the scores' last day already says.
