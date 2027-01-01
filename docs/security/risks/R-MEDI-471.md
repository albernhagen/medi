---
id: R-MEDI-471
severity: medium
status: open
owner: Andy
---

**Risk:** Dependabot now proposes new `golang` base image digests for the API. The digest decides which certificate authorities production trusts, and `rootcheck`, the build step that reads that list, looks for one root only. Nothing requires a person to review such a PR: `CODEOWNERS` doesn't list the Dockerfiles. If it merges on its own and the new list lacks a root an outside service needs, calls to that service fail in production.

**Mitigation / next step:** The [base image runbook](../../runbooks/container-base-image-digests.md) says to review a `golang` bump as a trust change and to look for `x509:` errors after the deploy. To enforce the review, add `CODEOWNERS` lines for `apps/api/Dockerfile` and `apps/api/cmd/mockproviders/Dockerfile`.

Part of [containers](../containers.md).
