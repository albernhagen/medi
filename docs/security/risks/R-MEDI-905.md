---
id: R-MEDI-905
severity: low
status: mitigated
owner: Andy
---

**Risk:** The job that fetches the ridge wind data also holds a token that can push branches and open PRs. A changed script or a hostile answer could try to use it for more than adding the data file.

**Mitigation / next step:** Checkout keeps no token (`persist-credentials: false`) and the fetch step gets none. Only the step that opens the PR sees it. That step adds one file, pushes a new branch and opens a PR; `main` stays protected, so a person's review and the checks come first. The script uses no installed packages, and both third-party actions are pinned to commit SHAs.

Part of the [ridge wind data workflow](../ridge-wind-data.md).
