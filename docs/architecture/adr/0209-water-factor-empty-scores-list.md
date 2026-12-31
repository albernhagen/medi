---
title: Store a water factor per saved location and model, and keep the factors when the scores list is empty
status: proposed
date: 2026-12-30
---

# ADR-0209: Store a water factor per saved location and model, and keep the factors when the scores list is empty

Supersedes [ADR-0181](0181-water-factor-per-area-and-model.md), and the part of [ADR-0208](0208-water-factor-stale-station-guard.md) that removes every factor when there are no scores at all. An empty scores list no longer removes the stored factors, and the `Scores` port now says when it must return an error. The other rules of ADR-0181 and ADR-0208 are unchanged.

## Context

Mountain forecasts give too little water. The forecast scores (ADR-0160, ADR-0178) already compare each model's past water forecast with what the paired SNOTEL or British Columbia station measured. MEDI-336 runs those scores each night for every saved location. A later change wants to show a total adjusted for the terrain, and needs a number per location and model to multiply by. That number must be worked out once a night and kept, not on each page view.

The scores reach this package through a port that has no adapter yet. Under ADR-0181 and ADR-0208, an empty list removed every stored factor in one commit. A future adapter could return an empty list when the nightly job failed or its stored scores were lost, and nothing told it not to (MEDI-536).

## Decision

- **A domain package, `apps/api/internal/waterfactor`.** Its ports are `Scores` (the newest nightly scores per saved location, as `forecastscore.Result`) and `Store` (the factors). `Service.Run` is called once each time the nightly scores refresh. It takes a clock, so tests use a fixed time.
- **The factor is measured water divided by forecast water,** from the 1-day-ahead score only, summed over the scores' period. Longer leads are left out: they mix forecast skill with timing.
- **Shrunk toward 1 when little water was measured.** The raw factor counts with a weight of measured / (measured + 4 in): no weight with no water, half at 4 inches over the period, close to full in a wet winter. Then it is limited to 0.8 to 2.0.
- **What qualifies.** The location needs scores with a station, a period of 60 to 90 days, and a last day no more than 3 days before the run's UTC date. A model needs at least 20 days with both a measured and a forecast value (the scores' own minimum) and at least 0.01 in of forecast water. A model that doesn't cover the point, such as NBM or RRFS in Canada, has no forecast days, so it gets no factor. No explicit map of model coverage is kept.
- **One Firestore document per location,** `waterFactors/{latE2}_{lonE2}`, the point rounded to hundredths of a degree like `forecastRecords`. It holds the station, the period, the time it was worked out and, per model, the factor, days and both sums. A location with no qualifying model has no document.
- **Replace, then remove, in one commit.** Each run replaces every qualifying location's whole document, so a model that no longer qualifies drops out, and deletes the document of every location that no longer qualifies or is no longer in a non-empty scores list, except where the stalled-scores rule below keeps it. All writes go in one Firestore commit, which applies all or none, so a failed run leaves the earlier factors as they were.
- **An empty scores list keeps the factors.** When the list is empty and factors are stored, the run writes nothing and reports `ErrNoScoresQualify`.
- **The `Scores` port reports failure as an error.** `Latest` must return an error, never an empty or shortened list, when it can't tell that the nightly job ran, can't find the scores that job stored, or can't read all of them. The service can't detect a shortened list, so the adapter's own tests must cover these cases.
- **Stalled scores keep the factors for up to 30 days (ADR-0208).** When the list has no fresh scores (a station and a last day at most 3 days old) and at least one location's last scored day is 4 to 30 days old, the run reports the same error: the nightly job has likely stopped. It removes only the factors of locations whose last scored day is more than 30 days old. A list of only "no station" answers still removes the factors.
- **Caps.** At most 500 writes a run, Firestore's limit for one commit; a run that would need more writes nothing and fails. Reading the stored points stops after 10 pages of 300.
- **Adapter:** `internal/waterfactor/firestorefactors`, over `internal/firestorerest`. `firestore.rules` deny every client.

## Consequences

- One small document per saved location (under 1 KB), with no expiry; it is replaced each night.
- This data store replaces none: nothing else keeps a correction per location and model.
- Nothing calls `Service.Run` until the nightly scores land with an adapter for `Scores`. Wiring it into that job is follow-up work.
- Above 500 saved locations a run fails. Medi is invite-only with about 10 users, so that is far off; the cap is then raised by splitting the commit and giving up all-or-nothing.
- When the last saved location is deleted, its factors stay and every run reports `ErrNoScoresQualify`. The next run with a non-empty list removes them, unless the stalled-scores rule above applies. ADR-0208's 30-day limit doesn't end this, because an empty list has no last scored day. The job that calls `Run` should expect this error when nothing is saved.
- Rejected: having the port also report the newest run date, so an empty answer after a good run could still remove factors. It changes the port's shape for a case that needs every user to delete every location, before any adapter exists to show what date it can supply.
- Rejected: a factor per days-ahead value (three times the data for a later change that needs one); shrinking by an equal prior added to both sums (it pulls a strong overforecast with little measured water far below 1 instead of toward it); one document for all locations (one bad write would touch every location, and it grows without bound); a write per location (a failed run would leave some locations new and some old).
