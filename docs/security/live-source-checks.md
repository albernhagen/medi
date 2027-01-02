# Security: live source checks workflow

Covers `.github/workflows/live-sources.yml` and `apps/api/internal/livetest` (MEDI-893): a workflow that runs the tests that call the real sources, and on request opens a PR with recorded samples. [How to run it](../runbooks/live-source-checks.md).

## Entry points

| Entry point                                                    | Who can start it                     | Credentials                                                                                  | Note                                                                             |
| -------------------------------------------------------------- | ------------------------------------ | -------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------- |
| Weekly schedule                                                | GitHub, on `main`                    | The workflow's own token, `contents: read`                                                   | Runs the `check` job only                                                        |
| `workflow_dispatch` from the Actions page                      | Repo collaborators with write access | `check`: same. `refresh`: `contents: write` and `pull-requests: write`, for the PR step only | One yes or no input. Never runs on `pull_request`                                |
| Outbound calls to the hosts in the workflow's request cap list | Only the two jobs                    | None; HTTPS                                                                                  | Each host has a cap. The guard in `livetest` refuses every other host and CAIC's |

No secret is used. Tests that need a key are not run.

## Risks

- [R-MEDI-893](risks/R-MEDI-893.md): the write token is used for more than adding samples, or a hostile answer lands in the repo.
- [R-MEDI-893-2](risks/R-MEDI-893-2.md): the checks send a source too many requests, or call a site whose terms rule it out.
