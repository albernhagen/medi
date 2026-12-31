---
title: Keep the issue date's wind, temperature, rain and freezing level in the daily forecast records
status: proposed
date: 2026-12-31
---

# ADR-0247: Keep the issue date's wind, temperature, rain and freezing level in the daily forecast records

## Context

Area history (epic MEDI-673) will show what the weather was on past days. The daily forecast records ([ADR-0167](0167-daily-forecast-records.md)) keep each model's water and snow for good. Wind and temperature are only in the saved Open-Meteo answers, which are deleted after 24 hours ([ADR-0115](0115-open-meteo-answers-and-daily-count-in-firestore.md)). A day not written down is lost.

Water scoring reads these records 20 at a time, and the Firestore client refuses an answer over 1 MiB. Before this change such an answer was at most about 0.7 MB, most of it the indentation of Firestore's JSON.

## Decision

- **Each model gets a `today` map** beside `waterIn` and `snowIn`: strongest gust, mean wind speed, wind direction, low, high, rain, and lowest and highest freezing level, all for the issue date (day 0). The fields are in [the feature doc](../../features/forecast-records.md#the-record).
- **Only day 0.** With all 15 days, 20 records would be about 3.4 MB, over the limit. With day 0 they are 0.9 MB. A test stores 20 full records and reads them back in one answer.
- **A value needs every hour of its column,** as water and snow do. Otherwise it is left out, never 0.
- **Direction is the one at the hour of the strongest gust.** AIFS and AIGFS send no gusts, so theirs is at the hour of the strongest wind speed.
- **Rain is the forecast page's rain water** ([ADR-0123](0123-eight-forecast-models-in-two-open-meteo-requests.md)), so rain on snow means the same in history as on the page. For most models it is the water left after Open-Meteo's snow, not their `rain` column.
- **A record still needs a whole day of water or snow from some model.** Weather alone doesn't make one.
- **Old records are not changed.** They have no `today`, and readers must accept that.

## Consequences

- A record grows by up to a third. The job makes no new Firestore or Open-Meteo call, and `models` already has no index.
- History has weather from the day this ships. Earlier days have water and snow only.
- About 0.14 MB is left under the 1 MiB limit. That is room for one more model or five more fields. Past it the test fails, and the read needs a smaller batch or a narrower field mask.

## Alternatives considered

- **Reading only `waterIn` for each model,** which would leave room for every day. The mask would have to name each model, so dropping a model from Medi would also drop its past water from the scores.
- **Smaller batches.** Every reader of the client would make more calls, for days ahead that nothing uses yet.
- **A new top-level field.** Firestore would index each value until Terraform exempts the field.
