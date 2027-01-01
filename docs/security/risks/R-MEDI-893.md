---
id: R-MEDI-893
severity: low
status: mitigated
owner: Andy
---

**Risk:** The job that records the live samples also holds a token that can push branches and open PRs. Changed code or a hostile answer from a source could try to use it for more than adding samples, or put unwanted content in the repo.

**Mitigation / next step:** The weekly job's token can only read. In the refresh job, checkout keeps no token (`persist-credentials: false`) and the step that calls the sources gets none; only the step that opens the PR sees it. That step adds files under `apps/api/internal`, pushes a new branch and opens a draft PR. An answer is saved only if it is JSON, under a file name the code picks, and nothing runs it. `main` stays protected, so a person's review and the checks come first.

Part of the [live source checks workflow](../live-source-checks.md).
