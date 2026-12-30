# Water factor per saved location and model

MEDI-355, [ADR-0209](../architecture/adr/0209-water-factor-empty-scores-list.md).

One in, one out: this adds one data store, `waterFactors`, and replaces none. Nothing else keeps a correction per location and model.

## Product

No user-visible change yet. Mountain forecasts give too little water. Each night Medi works out, for every saved location and weather model, how much more or less water the nearby station measured than the model forecast the day before. A later change can multiply a forecast by this factor to show a total adjusted for the terrain. Nothing applies it yet.

- **Factor:** measured water divided by forecast water, from the forecasts made 1 day ahead, over the nightly scores' period (60 to 90 days ending yesterday). Above 1 means the model forecast too little.
- **Little water, factor near 1.** The raw factor counts with a weight of measured / (measured + 4 in). With 4 inches measured over the period, a raw 1.5 becomes 1.25; with 40 inches, about 1.45; with none, 1.
- **Limits:** every factor is 0.8 to 2.0.
- **No factor** when the location has no station in range, the scores are for fewer than 60 or more than 90 days or more than 3 days old, or a model has fewer than 20 days with both a measured and a forecast value. NBM and RRFS cover only the US, so a point in Canada has no forecast days from them and no factor.
- **Removed** when a location or model no longer qualifies, or the location is no longer saved.
- **No scores at all.** When the scores list is empty and factors are stored, the run reports `ErrNoScoresQualify` and removes nothing, because lost scores would look the same. So the factors of the last saved location stay after it is deleted, until a later run has scores for some location.
- **Old scores.** When no location's scores qualify, at least one location's scores are more than 3 days old, and factors are stored, the run reports the same error and removes nothing. That looks like a failed or paused nightly job, not every station going away at once. Only fresh "no station" answers mean the locations lost their station: their factors are removed.
- **Repeated location.** When the scores list one location twice, the first entry that qualifies is used.
- **Failures.** When the scores or the stored factors can't be read, or the new ones can't be written, the run reports the error and every earlier factor stays as it was.

## Architecture

- `apps/api/internal/waterfactor` (domain): `FactorFor`, `Shrink` and `Clamp` hold the rules (`factor.go`); `Service.Run` reads the scores through the `Scores` port, reads which locations have factors and writes the new ones through the `Store` port (`service.go`). The `Scores` port must return an error, not an empty or shortened list, when it can't tell that the nightly job ran or can't read all its scores. Tests: `waterfactor_test.go`, with a fake store and a fixed clock.
- `apps/api/internal/waterfactor/firestorefactors` (adapter): the document `waterFactors/{latitude × 100}_{longitude × 100}`, such as `3790_-10771`. Fields: `latitude`, `longitude`, `station` (such as `713:CO:SNTL`), `network`, `from`, `to`, `computedAt`, and `models`, a map from the model's name to `factor`, `days`, `measuredIn` and `forecastIn`. Every run's writes go in one Firestore commit, at most 500. Tests: `firestorefactors_test.go`.
- Not wired yet: the nightly scores (MEDI-336) are not merged. Their job calls `Service.Run` after each refresh, with an adapter for `Scores`.

## Security

No new entry point or credential. The collection is written only by a server job over the existing Firestore client; `firestore.rules` refuse every browser and mobile client. It holds station ids, dates and numbers, nothing about a person but a rounded saved point, as `forecastRecords` already does.
