# Fetch the ridge wind errors

The workflow "Ridge wind data" compares each weather model's wind with what weather stations on nearby ridges measured, and opens a PR that adds the errors to `docs/spikes/data/ridge-wind.json`. They are for deciding whether Medi could show a wind per elevation. The running app never reads the file.

The workflow runs by itself when its script or workflow file lands on `main`.

## Run it again

1. Merge the last data PR first. A run adds to the file on `main`, so two open data PRs conflict.
2. On GitHub, open Actions, then "Ridge wind data", then "Run workflow" on `main`.
3. Leave "Last day to fetch" empty for the newest days, or enter a day two to six days ago as `YYYY-MM-DD`. Any other day fails the run. The stations' service keeps only 7 days of readings, so a run adds at most the five full days from six to two days ago. Run it every 5 days to miss none.
4. When the run finishes, its summary links the new PR. The PR was opened with the workflow's token, so CI doesn't start on its own: **close and reopen the PR** to run the checks.
5. If the summary says there was nothing to add, the file already has those days. No call was made and there is no PR.

If something goes wrong:

- **No PR could be opened.** Download the artifact `ridge-wind-data` from the run and add the file at `docs/spikes/data/ridge-wind.json` in a PR. To let the workflow open PRs, turn on "Allow GitHub Actions to create and approve pull requests" in the repo's Actions settings.
- **The run failed.** Read the failed step's log. It names the site and model or the station, and the HTTP status. Nothing was committed or uploaded; run it again later. One failed call fails the whole run, on purpose.

Each run makes 38 Open-Meteo requests, about 59 weighted calls, and stops before it would pass 150 ([how calls are weighted](../features/open-meteo-call-budget.md)). It also stops at 400 National Weather Service requests, which are free.

## What is compared

- **Sites:** Red Mountain Pass, Alta, Jackson Hole and Rogers Pass (`scripts/ridge-wind-data/sites.mjs`).
- **Stations:** those the National Weather Service lists for the site that are within 15 miles, at least 500 ft above it, and reported wind. Rogers Pass is in Canada, so it has none.
- **Models:** Medi's eight, plus ECMWF's 0.25° model (`ecmwf_ifs025`), from Open-Meteo's archive of past forecasts at the site's own coordinates, as the app would ask for them.
- **Station wind:** the reading nearest to each hour, at most 30 minutes from it. Readings the Weather Service marked as rejected or bad are left out. An anemometer stuck at 0 under ice is not noticed, so a station with a large positive error needs a second look.
- **Wind at station height:** a straight line between the nearest pressure levels below and above the station, by the heights the model gave them for that hour. There is no value when a level is missing on one side.

## The file

- `dates`: every UTC day in the file.
- `statistics`: one row per site, station and model, over all runs. `tenMeterWind` is the model's wind 10 m above the ground at the site; `windAtStationHeight` is the one worked out for the station. Each has `allHours` and `windyHours` (the station read 25 mph or more), with `hours` compared, `averageError` (forecast minus station, in mph: positive means the forecast blew too hard) and `averageAbsoluteError`. An average of no hours is `null`.
- `runs`: what each run added, never changed by a later one.
  - `dates`, `fetchedAt`, `weightedCalls`, and `statistics` for that run alone.
  - `costs`: what Open-Meteo charged for two 14-day requests to its live forecast, for wind and height at six pressure levels: GFS only, and every model that had them. `measured` is its `X-RateLimit-Cost` header; `expected` is Medi's formula.
  - `sites`: for each, the `stations` with their distance and height, and `stationsMissing` when there are none. `stationsWithoutWind` lists the IDs of stations near and high enough that sent no wind. `models` says which pressure levels (hPa) had wind and which had heights; `missing` means the model sent no wind at all.

Station readings are not in the file, the artifact or the log, because their owners' terms are unchecked.
