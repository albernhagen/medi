# Security: snow ratio data workflow

Covers `.github/workflows/snow-ratio-data.yml` and `scripts/snow-ratio-data/` (MEDI-470): a workflow that fetches past forecasts from Open-Meteo and opens a PR with them.

## Entry points

| Entry point                                                | Who can start it                     | Credentials                                                                      | Note                                                              |
| ---------------------------------------------------------- | ------------------------------------ | -------------------------------------------------------------------------------- | ----------------------------------------------------------------- |
| Push to `main` touching the script or the workflow         | Whoever can merge to `main`          | The workflow's own token, `contents: write` and `pull-requests: write`, this job | Never runs on `pull_request`, so a branch can't run it            |
| `workflow_dispatch` from the Actions page                  | Repo collaborators with write access | Same                                                                             | One optional input, a date, passed through an env variable        |
| Outbound calls to `historical-forecast-api.open-meteo.com` | Only the job                         | None; HTTPS                                                                      | 24 requests, 60-second timeout each, capped at 300 weighted calls |

## Risks

| ID           | Risk                                                                                   | Severity | Control                                                                                                                                                                                                                                        |
| ------------ | -------------------------------------------------------------------------------------- | -------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-470   | The write token is used for more than adding the data file, or leaks to the fetch step | low      | Checkout keeps no token (`persist-credentials: false`); the fetch step gets no token; only the PR step sees it, through `gh auth setup-git`. It pushes a new branch and opens a PR; `main` stays protected and the PR needs review and checks. |
| R-MEDI-470-2 | A wrong or hostile Open-Meteo answer lands in the repo                                 | low      | The answer is stored only as JSON numbers and strings in a test data file, read by tests, never run. The script checks every column and hour count. A person reviews the PR before it merges.                                                  |

The end date input goes to the script through an env variable, never into the shell text, and the script accepts only `YYYY-MM-DD` dates that aren't in the future. Calls stop before 300 weighted calls a run, well under Open-Meteo's free 10,000 a day; the workflow runs one at a time (`concurrency`) and times out after 15 minutes.
