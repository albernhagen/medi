---
title: Store a water factor per saved location and model, worked out from the nightly scores
status: superseded by ADR-0209; its "Stalled scores keep the factors" rule was superseded first by ADR-0208
date: 2026-12-30
---

# ADR-0181: Store a water factor per saved location and model, worked out from the nightly scores

## Context

Mountain forecasts give too little water. The forecast scores (ADR-0160, ADR-0178) already compare each model's past water forecast with what the paired SNOTEL or British Columbia station measured. MEDI-336 runs those scores each night for every saved location. A later change wants to show a total adjusted for the terrain, and needs a number per location and model to multiply by. That number must be worked out once a night and kept, not on each page view.

MEDI-336 is not merged yet, so its scores reach this change through a port with no adapter.

## Decision

- **A new domain package, `apps/api/internal/waterfactor`.** Its ports are `Scores` (the newest nightly scores per saved location, as `forecastscore.Result`) and `Store` (the factors). `Service.Run` is called once each time the nightly scores refresh. It takes a clock, so tests use a fixed time.
- **The factor is measured water divided by forecast water,** from the 1-day-ahead score only, summed over the scores' period. Longer leads are left out: they mix forecast skill with timing.
- **Shrunk toward 1 when little water was measured.** The raw factor counts with a weight of measured / (measured + 4 in): no weight with no water, half at 4 inches over the period, close to full in a wet winter. Then it is limited to 0.8 to 2.0.
- **What qualifies.** The location needs scores with a station, a period of 60 to 90 days, and a last day no more than 3 days before the run's UTC date. A model needs at least 20 days with both a measured and a forecast value (the scores' own minimum) and at least 0.01 in of forecast water. A model that doesn't cover the point, such as NBM or RRFS in Canada, has no forecast days, so it gets no factor. No explicit map of model coverage is kept.
- **One Firestore document per location,** `waterFactors/{latE2}_{lonE2}`, the point rounded to hundredths of a degree like `forecastRecords`. It holds the station, the period, the time it was worked out and, per model, the factor, days and both sums. A location with no qualifying model has no document.
- **Replace, then remove, in one commit.** Each run replaces every qualifying location's whole document, so a model that no longer qualifies drops out, and deletes the document of every location that no longer qualifies or is no longer saved. All writes go in one Firestore commit, which applies all or none, so a failed run leaves the earlier factors as they were.
- **Stalled scores keep the factors.** When no location qualifies and at least one location's scores are more than 3 days old, the run removes nothing and reports an error: the nightly job has likely stopped. No scores at all, or only fresh "no station" answers, still remove the factors, so deleting the last saved location clears its factor.
- **Caps.** At most 500 writes a run, Firestore's limit for one commit; a run that would need more writes nothing and fails. Reading the stored points stops after 10 pages of 300.
- **Adapter:** `internal/waterfactor/firestorefactors`, over `internal/firestorerest`. `firestore.rules` deny every client.

## Consequences

- One small document per saved location (under 1 KB), with no expiry; it is replaced each night.
- This is a new data store and replaces none: nothing else keeps a correction per location and model.
- Nothing calls `Service.Run` until MEDI-336's nightly scores land with an adapter for `Scores`. Wiring it into that job is follow-up work.
- Above 500 saved locations a run fails. Medi is invite-only with about 10 users, so that is far off; the cap is then raised by splitting the commit and giving up all-or-nothing.
- Rejected: a factor per days-ahead value (three times the data for a later change that needs one); shrinking by an equal prior added to both sums (it pulls a strong overforecast with little measured water far below 1 instead of toward it); one document for all locations (one bad write would touch every location, and it grows without bound); a write per location (a failed run would leave some locations new and some old).
