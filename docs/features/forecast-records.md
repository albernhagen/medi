# Forecast records

MEDI-343, [ADR-0167](../architecture/adr/0167-daily-forecast-records.md). Weather for the issue date: MEDI-675, [ADR-0247](../architecture/adr/0247-weather-in-daily-forecast-records.md).

## Product

No user-visible change. Once a day Medi writes down what each weather model forecast for every saved area it has a fresh forecast for, so that later tickets can compare it with what was measured and say which models do well where. Each record also keeps that day's wind, temperature, rain and freezing level, for area history: [`GET /history`](area-history.md) reads it. Saved forecasts are deleted after a day; these records stay.

## How it works

`apps/api/cmd/forecastcheck -project <id>` runs once a day, at 07:50 Denver time, after the digest has saved the morning's forecasts:

1. It reads the point of every user's saved areas and rounds each to 0.01 degrees, as the forecast cache does. Areas that round to the same point, whoever saved them, share one record.
2. For each point it takes the newest forecast saved in `openMeteoAnswers` in the last 24 hours. It never calls Open-Meteo. A point with none is logged and skipped. It also takes the wind and temperature aloft saved beside that forecast ([ADR-0278](../architecture/adr/0278-fitted-fallback-snow-ratio.md)); with none, snow is worked out from the temperature alone, as on the page. If reading either fails, the point counts as failed.
3. It adds up each model's hours by local date: water, and the snow depth the forecast page shows. Day 0 is the local date, in the area's time zone, on which Medi fetched the forecast.
4. For day 0 only, it works out each model's wind, low and high temperature, rain and freezing level.
5. It stores one document per point and issue date in `forecastRecords`. Running again the same day replaces it. A forecast fetched on an earlier date, such as by someone who opened the page the evening before, is stored only if that date has no record yet, so the morning's record stays.

**Gaps.** A point has a record only for a day on which something fetched its forecast: the daily email, or someone opening the area in Medi. The email fetches nothing for an area whose "Morning summary" email is off ([daily-digest.md](daily-digest.md), MEDI-586). So that area gets no record on a day nobody opens it, unless another area at the same rounded point is fetched. The day can't be recorded later, which leaves a gap for later scoring. ADR-0167 accepts this. With no forecast saved in the last 24 hours, the run logs `no saved forecast for the point; skipped` and doesn't count it as a failure.

A model is left out of a day it has no value for, or covers only in part, because a total over part of a day is too low. It is never stored as 0. The same goes for each day 0 value: with an hour missing in a column it needs, the value is left out. If no model has a whole day of water or snow, no record is stored and the point counts as failed. The page asks for 14 days, so records hold days 0 to 13 today; day 14 is kept if the forecast ever reaches it.

## The record

`forecastRecords/{latitude × 100}_{longitude × 100}_{issue date}`, such as `3790_-10771_2026-12-30`:

| Field                   | Meaning                                                                                                                                             |
| ----------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| `latitude`, `longitude` | The rounded point                                                                                                                                   |
| `issueDate`, `timeZone` | The local date of the fetch, and the zone it is in                                                                                                  |
| `fetchedAt`             | When Medi got the forecast from Open-Meteo                                                                                                          |
| `elevationM`            | The elevation the forecast was for. It changes temperature and so snow, not water                                                                   |
| `recordedAt`            | When the record was written                                                                                                                         |
| `models`                | By model ID (such as `GfsSeamless`): `waterIn` and `snowIn`, each a map from days ahead (`"0"` to `"14"`) to inches for the day, and `today`, below |

`today` holds the model's values for the issue date. Records written before MEDI-675 have none, and a value the model doesn't give has no field.

| Field                             | Meaning                                                                                                                                                 |
| --------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `gustMph`                         | Strongest gust. AIFS and AIGFS send none                                                                                                                |
| `windMph`                         | Mean of the hourly wind speeds                                                                                                                          |
| `windFromDeg`                     | Where the wind comes from, in degrees, at the hour of the strongest gust. With no `gustMph`, at the hour of the strongest wind speed                    |
| `lowF`, `highF`                   | Low and high temperature at `elevationM`                                                                                                                |
| `rainIn`                          | Water that falls as rain, split as on the forecast page. Rounding can leave under 0.001 in on a snowy day, so count rain from 0.01 in, as the page does |
| `freezingLowFt`, `freezingHighFt` | Lowest and highest freezing level, in feet above sea level. Only GFS, ICON and RRFS send it                                                             |

## Exit codes

0 when every point was recorded or had no saved forecast. 1 when a point failed (the log names the point and the error, and the other points are still recorded) or the run stopped early. 2 for a bad setting.

Each run that got past its settings also stores when it finished and whether it worked (exit code 0), for the owner's [Status section](admin-status.md) (MEDI-609). If that can't be written, the run logs a warning and its exit code stays the same.

A failed run sends an email ([what to do](../runbooks/alerts.md#forecast-records)). Its runs and logs are in [Cloud Run jobs](https://console.cloud.google.com/run/jobs), `medi-forecast-check`.
