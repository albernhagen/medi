# Water factor per saved location and model

MEDI-355, [ADR-0209](../architecture/adr/0209-water-factor-empty-scores-list.md). Old scores: MEDI-535, [ADR-0208](../architecture/adr/0208-water-factor-stale-station-guard.md).

One in, one out: this adds one data store, `waterFactors`, and replaces none. Nothing else keeps a correction per location and model.

## Product

No user-visible change yet. Mountain forecasts give too little water. Each night Medi works out, for every saved location and weather model, how much more or less water the nearby station measured than the model forecast the day before. A later change can multiply a forecast by this factor to show a total adjusted for the terrain. Nothing applies it yet.

- **Factor:** measured water divided by forecast water, from the forecasts made 1 day ahead, over the nightly scores' period (60 to 90 days ending yesterday). Above 1 means the model forecast too little.
- **Little water, factor near 1.** The raw factor counts with a weight of measured / (measured + 4 in). With 4 inches measured over the period, a raw 1.5 becomes 1.25; with 40 inches, about 1.45; with none, 1.
- **Limits:** every factor is 0.8 to 2.0.
- **No factor** when the location has no station in range, the scores are for fewer than 60 or more than 90 days or more than 3 days old, or a model has fewer than 20 days with both a measured and a forecast value. NBM and RRFS cover only the US, so a point in Canada has no forecast days from them and no factor.
- **Removed** when a location or model no longer qualifies, or the location is no longer saved.
- **No scores at all.** When the scores list is empty and factors are stored, the run reports `ErrNoScoresQualify` and removes nothing, because lost scores would look the same. So the factors of the last saved location stay after it is deleted, until a later run has scores for some location. The 30-day limit below doesn't apply: an empty list has no last scored day.
- **Old scores.** Scores are fresh when the location has a station and their last day is at most 3 days old.
  - When at least one location has fresh scores, the nightly job is running. A location with older scores loses its factor in that run, like any other that no longer qualifies.
  - When none has, the job may have failed or paused. The run keeps the stored factors and reports `ErrNoScoresQualify`, but removes the factor of any location whose last scored day is more than 30 days old. So a single saved location whose station stopped reporting loses its factor on day 31, and the errors stop.
  - When every old score is past 30 days, or there are only "no station" answers, every factor is removed and the run reports no error.
- **Repeated location.** When the scores list one location twice, the first entry that qualifies is used.
- **Failures.** When the scores or the stored factors can't be read, or the new ones can't be written, the run reports the error and every earlier factor stays as it was.

## Architecture

- `apps/api/internal/waterfactor` (domain): `FactorFor`, `Shrink` and `Clamp` hold the rules (`factor.go`); `Service.Run` reads the scores through the `Scores` port, reads which locations have factors and writes the new ones through the `Store` port (`service.go`). `MaxStaleDays` (3) and `MaxKeepDays` (30) are the age limits; `stalled` decides whether the job looks stopped. The `Scores` port must return an error, not an empty or shortened list, when it can't tell that the nightly job ran or can't read all its scores. Tests: `waterfactor_test.go`, with a fake store and a fixed clock.
- `apps/api/internal/waterfactor/firestorefactors` (adapter): the document `waterFactors/{latitude × 100}_{longitude × 100}`, such as `3790_-10771`. Fields: `latitude`, `longitude`, `station` (such as `713:CO:SNTL`), `network`, `from`, `to`, `computedAt`, and `models`, a map from the model's name to `factor`, `days`, `measuredIn` and `forecastIn`. Every run's writes go in one Firestore commit, at most 500. Tests: `firestorefactors_test.go`.
- A [report run by hand](water-factor-report.md) refits the factors without the newest 14 days and compares raw and adjusted totals on them.
- Not wired yet: the nightly scores (MEDI-336) are not merged. Their job calls `Service.Run` after each refresh, with an adapter for `Scores`.

## Security

No new entry point or credential. The collection is written only by a server job over the existing Firestore client; `firestore.rules` refuse every browser and mobile client. It holds station ids, dates and numbers, nothing about a person but a rounded saved point, as `forecastRecords` already does.
