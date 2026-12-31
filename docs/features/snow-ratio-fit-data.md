# Snow ratio fit data

A GitHub workflow fetches 60 days of past forecasts at 12 mountain points and opens a PR that adds them as one file. The snow ratio Medi falls back on when NBM has no usable ratio is fitted to it ([ADR-0278](../architecture/adr/0278-fitted-fallback-snow-ratio.md), MEDI-337). The running app never reads the file; `apps/api/internal/weather/snowratio_fit_test.go` does the fit from it again on every test run, so new data that changes the fit fails that test until the rule and its ADR are updated.

## Product

- No one runs a command on a laptop. The workflow runs when `scripts/snow-ratio-data/**` or `.github/workflows/snow-ratio-data.yml` lands on `main`, or from the Actions page ("Snow ratio data", "Run workflow"), with an optional last day. Steps: [runbook](../runbooks/snow-ratio-data.md).
- The 60 days end two days before the run (UTC), so Open-Meteo's archive holds every hour of them.
- Each point gets two requests. NBM: snowfall, water (precipitation) and surface temperature. GFS: surface temperature, and temperature, wind speed and wind direction at 850, 800, 750, 700 and 650 hPa. Units: °F, inches, mph, degrees; hours in UTC.
- Points: five maritime (Schweitzer Basin, Mt Hood, Palisades Tahoe, Stevens Pass, Mt Baker) and seven inland (Snowslide Canyon, Red Mountain Pass, Berthoud Summit, Alta, Teton Pass, Wolf Creek Pass, Big Sky). Schweitzer Basin, Mt Hood and Snowslide Canyon are where the review found the curve too high. Stevens Pass, Mt Baker, Wolf Creek Pass and Big Sky are held out: MEDI-337 checks its fit on them and leaves them out of the fit. Snowslide Canyon is in Coconino County, Arizona. Its coordinates and elevation are those of SNOTEL station 927 (`927:AZ:SNTL`, 9720 ft) in the NRCS station service.
- The run makes 24 requests, about 134 weighted calls, and stops before it would pass 300. It checks the whole plan before the first call, then counts each call before making it.
- If any call fails or an answer is short or empty, the run fails and nothing is committed or uploaded.
- When the fetch works, the workflow pushes the branch `MEDI-470/snow-ratio-data-<run id>-<attempt>` and opens a PR. If the push or the PR fails, it uploads the file as the artifact `snow-ratio-fit-data` (kept 30 days) and says so in the run summary.

## The file

`apps/api/internal/weather/testdata/snowratiofit/snowratiofit.json`, about 2 MB:

- `startDate`, `endDate`, `fetchedAt`, `source` (the Open-Meteo address), `units`, `weightedCalls` and `weightedCallCap`.
- `heldOut`: the IDs of the held-out points.
- `time`: the hours, shared by every point.
- `points`: each with `id`, `name`, `climate` (`inland` or `maritime`), `heldOut`, `latitude`, `longitude`, `elevation` (meters), and `nbm` and `gfs`, each a model name and one array per variable, the same length as `time`. A missing hour is `null`.

## How it works

- `scripts/snow-ratio-data/points.mjs`: the 12 points. Editing it on `main` runs the workflow again.
- `scripts/snow-ratio-data/fetch.mjs`: asks Open-Meteo's Historical Forecast API (`historical-forecast-api.open-meteo.com`), which keeps the early hours of each past model run. Models: `ncep_nbm_conus` and `gfs_global`. Each request counts as `max(1, variables × models / 10) × max(1, days / 14)`, the formula the API's [daily call cap](open-meteo-call-budget.md) uses: 4.29 for NBM and 6.86 for GFS over 60 days. It writes a temporary file and renames it only after every call worked.
- `.github/workflows/snow-ratio-data.yml`: runs the script, then commits the file and opens the PR with the workflow's token, or uploads the artifact.
- Tests: `scripts/snow-ratio-data/fetch.test.mjs`, with a fake fetch and no network: the cost formula, the cap, the points, the request addresses, a failure part way, and that nothing is written after a failure.
- The runner's address is not the API's, so these calls don't spend from the API's or the digest's Open-Meteo caps; the 300 cap keeps them well inside the free tier's 10,000 a day.
