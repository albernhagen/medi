# Fetch the snow ratio fit data

The workflow "Snow ratio data" fetches 60 days of past forecasts for MEDI-337 and opens a PR with them ([feature](../features/snow-ratio-fit-data.md)). It runs by itself when its script or workflow file lands on `main`. To run it again:

1. On GitHub, open Actions, then "Snow ratio data", then "Run workflow" on `main`.
2. Leave "Last day to fetch" empty for the 60 days ending two days ago, or enter an earlier day as `YYYY-MM-DD`.
3. When the run finishes, its summary links the new PR. The PR was opened with the workflow's token, so CI doesn't start on its own: close and reopen the PR, or push to it, to run the checks.
4. If the summary says no PR could be opened, download the artifact `snow-ratio-fit-data` from the run and add the file at `apps/api/internal/weather/testdata/snowratiofit/snowratiofit.json` in a PR. To let the workflow open PRs, turn on "Allow GitHub Actions to create and approve pull requests" in the repo's Actions settings.
5. If the run failed, read the failed step's log. The script names the point and request that failed and the HTTP status. Nothing was committed; run it again later.

Each run makes at most 300 weighted Open-Meteo calls (about 134 normally). Open-Meteo's free tier allows 10,000 a day, so a few runs a day are fine.
