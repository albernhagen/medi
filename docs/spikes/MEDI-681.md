# MEDI-681: Can past wind and temperature be filled back to October 1?

## Answer

**Fill temperature from the snow stations, and leave wind and freezing level starting at the first saved day.** The first saved day is the first day Medi's own daily record holds weather for a point ([forecast records](../features/forecast-records.md)).

- **A model backfill looks possible and cheap, but nothing here proves it works.** The service would be Open-Meteo's Historical Forecast API (`historical-forecast-api.open-meteo.com`). One point for October 1 to December 31 (92 days) costs 26.3 weighted calls, and 60 points cost 1,577. A weighted call is the unit Open-Meteo's limits count; one large request is many of them.
- **Measured temperature already works in code.** [Station history](../features/station-history.md) returns a station's daily low and high for any date range, so it needs no backfill, no new storage and no Open-Meteo calls. The temperatures in its test sample are made up, so it still needs a live check (check 1 below).

## What could not be reached

The build sandbox refused `open-meteo.com`, `historical-forecast-api.open-meteo.com` and `wcc.sc.egov.usda.gov` (the SNOTEL host, the US snow stations) with HTTP 403 on 2026-12-31. No documentation page or live answer was read. What follows comes from this repo. Statements marked "from memory" were not checked.

## Which service

| Service (`…open-meteo.com`)                     | What it gives                                          | Evidence                                                                        | Verdict                                                             |
| ----------------------------------------------- | ------------------------------------------------------ | ------------------------------------------------------------------------------- | ------------------------------------------------------------------- |
| Historical Forecast (`historical-forecast-api`) | The early hours of each past model run, joined by time | Answered for 2026-10-31 to 12-29 (see below)                                    | Use this one if Medi backfills                                      |
| Previous Runs (`previous-runs-api`)             | What a model forecast 1 to 7 days before each hour     | Medi asks it for precipitation only. The ticket says that works                 | No: a day-ahead value is older than the morning forecast Medi saves |
| Archive (`archive-api`)                         | One reconstruction of past weather                     | From memory: not Medi's eight models, about 5 days behind, no freezing level    | No                                                                  |
| Forecast (`api`), asking for past days          | The same joined series as Historical Forecast          | From memory: reaches back 92 days, so October 1 drops out after January 1, 2027 | No                                                                  |

**What the repo shows for Historical Forecast.** `apps/api/internal/weather/testdata/snowratiofit/snowratiofit.json` was fetched from it on 2026-12-31 for 12 mountain points and 60 days. No hour is missing in:

- NBM (the US blend of models): temperature, precipitation, snowfall.
- GFS (the US global model, asked for as `gfs_global`): temperature, and wind speed and direction at five heights in the air (850 to 650 hPa).

It does **not** show wind at 10 m, gusts, freezing level, October 1 to 30, or the other six models.

**Expected gaps by model.** In the live forecast, AIFS and AIGFS (the two machine-learned models) send no gusts. Only GFS, ICON and RRFS send freezing level. The past data may have more gaps, for example if a newer model such as RRFS starts after October 1.

**Backfilled and saved values would differ.** A saved day holds that morning's forecast. The backfill joins later, shorter-range runs, so it is closer to what happened.

## Cost

Open-Meteo charges `max(1, variables × models / 10) × max(1, days / 14)`. Medi's code uses this formula, checked against Open-Meteo's charge header (`X-RateLimit-Cost`) on the forecast host only. All rows are for 92 days; each extra day adds 0.29 to the first row's cost per point.

| Request                                                            | 1 point | 10 points | 60 points | 100 points |
| ------------------------------------------------------------------ | ------- | --------- | --------- | ---------- |
| Gust, wind speed, direction, temperature, freezing level; 8 models | 26.3    | 263       | 1,577     | 2,629      |
| The same without temperature (stations fill it); 8 models          | 21.0    | 210       | 1,262     | 2,103      |
| All five from one model (GFS)                                      | 6.6     | 66        | 394       | 657        |
| Temperature from stations only                                     | 0       | 0         | 0         | 0          |

The saved records also hold rain. Filling it adds precipitation, rain and snowfall: 42.1 per point, 2,523 for 60.

**How many saved points there are is not in the repo.** 60 is a planning figure: the most distinct points one daily email run reads (about 6 areas for each of 10 people). The real count is in the log of the daily `medi-forecast-check` job: `Forecast records: N points, …`.

**Against the daily limit.** 1,577 calls is 16% of one day's allowance. The free tier allows 600 calls a minute, 5,000 an hour and 10,000 a day. Medi's own daily caps already add up to 9,950: 8,000 for the site, 1,500 for the email job and 450 for the benchmark job ([call budget](../features/open-meteo-call-budget.md)). So a backfill must spend inside one of them. The natural place is the email job's existing backfill share of 300 a day ([water history backfill](../features/score-backfill.md)): 11 points a day, so 60 points take 6 days. Newly saved points also draw on that share for their water history.

## Station temperature against a model

The station is better for what happened.

| For                                                                     | Against                                                                                                          |
| ----------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| Measured, not modelled                                                  | Measured at the station, up to 25 miles away. 1,000 ft of height difference is about 3.6 °F                      |
| Any past date, so areas saved later are covered too                     | No value where no station is within 25 miles, or where the nearest is in Alberta                                 |
| Already built; SNOTEL serves its whole record                           | British Columbia has temperature only from October 1 of the current season, and loses this season next October 1 |
| No Open-Meteo calls (history has its own cap of 500 SNOTEL calls a day) | The station is picked for its snow readings. If it has no temperature, no other station is tried                 |

The History view should show station temperature for **every** past day, with the station's name and elevation. Switching from station to model values on the first saved day would put a false step in the chart.

## Why not backfill wind and freezing level now

The call cost is small. The reasons are elsewhere:

- **Nothing confirms gusts or freezing level for past days.**
- **It needs new code for one stretch of past days:** a request, a place to store the values, a run in the email job and a security note. Don't write them into `forecastRecords`, which holds what was forecast each morning and feeds the model scores.
- **It doesn't stop new areas starting empty.** An area saved in February has no records before February. A one-off run does nothing for it.
- **It can probably wait.** From memory, Historical Forecast keeps several years, so October 2026 can be fetched after the History view exists and the gap can be judged on screen. Check 3 below tests this; if it keeps only months, decide sooner.

| Option                                   | Open-Meteo cost for 60 points | What the user sees for October to December                                 |
| ---------------------------------------- | ----------------------------- | -------------------------------------------------------------------------- |
| **Temperature from stations only**       | 0                             | Measured temperature where a station has it; wind and freezing level empty |
| Backfill all from Historical Forecast    | 1,577, over 6 days            | Model wind, temperature and freezing level, with gaps for some models      |
| Leave every strip at the first saved day | 0                             | All empty, although the temperature is already available                   |

## Live checks still needed

These need network access. A GitHub workflow can do checks 1 to 3, as the [snow ratio data](../features/snow-ratio-fit-data.md) workflow does.

1. **Station temperature.** In `apps/api`, run `go test -tags integration -run TestHistoryService_Integration ./internal/snowpack`. It asks SNOTEL station 713 for December 1 to 7 and fails if a low or high is missing. Then ask for October 1 to today at the saved points (their coordinates need the access in check 5).
2. **Historical Forecast columns and cost.** Run the request below with `curl -i`. Record which model columns are empty and from when, and the `X-RateLimit-Cost` header (the formula predicts 26.0 for these 91 days).

   ```
   https://historical-forecast-api.open-meteo.com/v1/forecast?latitude=37.90&longitude=-107.71&start_date=2026-10-01&end_date=2026-12-30&timezone=America/Denver&hourly=temperature_2m,wind_speed_10m,wind_direction_10m,wind_gusts_10m,freezing_level_height&models=ncep_nbm_conus,ecmwf_ifs,ecmwf_aifs025_single,gfs_seamless,ncep_aigfs025,gem_seamless,icon_seamless,ncep_rrfs_conus&wind_speed_unit=mph&temperature_unit=fahrenheit
   ```

3. **How far back it keeps data.** The same request for `start_date=2025-10-01&end_date=2025-10-07` (about 4 calls).
4. **Terms.** Confirm on open-meteo.com that the free non-commercial tier and its limits cover the historical host.
5. **Saved point count.** Read the latest `medi-forecast-check` log line. This needs access to Medi's Google Cloud project.

## Proposed follow-up tickets

1. **In the History view work (MEDI-673):** temperature from station history for every past day, labelled with the station and its elevation; wind and freezing level from the saved records, shown as missing before the first one.
2. **Run live checks 1 to 3 with a GitHub workflow** and add the results here.
3. **Only if wind and freezing level for past days are wanted:** backfill them from Historical Forecast within the 300 a day share, stored apart from `forecastRecords`. Decide first whether it also runs for each newly saved area.
