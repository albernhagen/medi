# Security: ridge wind data workflow

Covers `.github/workflows/ridge-wind-data.yml` and `scripts/ridge-wind-data/` (MEDI-905): a workflow that compares forecast winds with ridge weather stations and opens a PR with the errors. [How to run it](../runbooks/ridge-wind-data.md).

## Entry points

| Entry point                                                                                         | Who can start it                     | Credentials                                                                      | Note                                                                                    |
| --------------------------------------------------------------------------------------------------- | ------------------------------------ | -------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------- |
| Push to `main` touching the script or the workflow                                                  | Whoever can merge to `main`          | The workflow's own token, `contents: write` and `pull-requests: write`, this job | Never runs on `pull_request`, so a PR can't start it                                    |
| `workflow_dispatch` from the Actions page                                                           | Repo collaborators with write access | Same                                                                             | One optional input, a date, passed through an env variable and checked by the script    |
| Outbound calls to `historical-forecast-api.open-meteo.com`, `api.open-meteo.com`, `api.weather.gov` | Only the job                         | None; HTTPS                                                                      | 60-second timeout each; capped at 150 weighted Open-Meteo calls and 400 to the stations |

The station list's address comes from the Weather Service's own answer. The script refuses one that isn't on `https://api.weather.gov/`.

## Risks

- [R-MEDI-905](risks/R-MEDI-905.md): the write token is used for more than adding the data file.
- [R-MEDI-905-2](risks/R-MEDI-905-2.md): station readings get published, or a wrong answer lands in the repo.
