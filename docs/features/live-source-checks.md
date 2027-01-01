# Live source checks

Every Monday a GitHub workflow calls the real weather, snow, avalanche and place services Medi reads, and fails when one no longer answers the way Medi expects. Before, these tests ran only when a person ran them, so a source could change a field and Medi would quietly show less.

## Product

- Nothing in the app changes. A failed run shows in GitHub Actions, where the platform's alerts see it.
- Started by hand with "refresh_samples", the workflow records the samples the unit tests read again and opens a draft PR with the ones that changed. Steps for both: [runbook](../runbooks/live-source-checks.md).

## What is checked

Each source has live tests, Go tests behind the build tag `integration`:

| Source                                | Checked                                                                                |
| ------------------------------------- | -------------------------------------------------------------------------------------- |
| Open-Meteo                            | The forecast for every model, and the wind and temperature aloft                       |
| avalanche.org, Avalanche Canada       | The US zone map and a Colorado forecast, and both countries' zones with their danger   |
| National Weather Service (NWS)        | A point, the forecast discussion and active alerts                                     |
| Environment Canada                    | Every field read from town forecasts and alerts, type, colour and match count included |
| SNOTEL (US snow stations)             | The station list, daily values, nearby stations and station history                    |
| British Columbia snow stations        | The station list, hourly files, daily water, the season and the archives               |
| NOAA snow analysis                    | A map tile, a value and the valid time, for depth and water                            |
| USGS, OpenStreetMap's reverse geocode | One point's elevation, one point's address                                             |
| Photon (place search)                 | "red mountain pass" by name, and the peaks near it                                     |

Left out: the Colorado Avalanche Information Center's (CAIC's) own site, whose terms rule out automated checks; Claude, Gemini and YouTube, which need a key; and the Firestore tests, which need the emulator. Colorado's forecasts are read from avalanche.org.

Two checks depend on the day. Environment Canada's alert fields are checked only when an alert is out in one of five parts of the country, and the colour only when a warning is. A US forecast is skipped while its zone is marked off-season.

## Architecture

- `.github/workflows/live-sources.yml`: the `check` job runs each source's packages in turn, tries a failed source once more after 30 seconds, and fails at the end if any failed twice, so one bad source doesn't hide another. The `refresh` job runs `TestCaptureSnapshots` in `apps/api/cmd/snapshot` once. If some sources fail, it still opens the PR with the rest, then fails.
- **Caps:** `LIVE_REQUEST_CAPS` in the workflow is the most requests one run sends each source, retries and redirects included. Each is at least twice the most one attempt can send, so the retry is never refused. The run's summary shows the number sent beside each cap.
- `apps/api/internal/livetest`: each package with live tests calls `livetest.Main` from its `TestMain`. That puts a guard under every HTTP client, which counts requests in one file the whole run shares. It refuses a request over the cap, one to a host with no cap, and any to CAIC's hosts, even in a run by hand.
- **Open-Meteo:** the weekly run sends 3 requests, 6 with the retry. Each counts as at most 8 of Open-Meteo's own calls ([how calls are weighted](open-meteo-call-budget.md)), so a run stays under 50. A refresh sends 3 requests that count as about 73, because each of an ensemble's forecasts counts as a model. They come from GitHub's address, not from the API's daily budget.
- **A new live test** needs `Integration` in its name, a `TestMain` in its package, and its package in the workflow's `SOURCES`. `apps/api/internal/livetest/workflow_test.go` fails when one is missing. A new host also needs a cap, or its requests are refused.
