---
id: R-MEDI-893-2
severity: low
status: mitigated
owner: Andy
---

**Risk:** A changed test or a retry loop could send a free service more requests than its terms allow, and get Medi blocked. A test could also call the Colorado Avalanche Information Center's (CAIC's) own site, whose terms rule out automated checks.

**Mitigation / next step:** The workflow lists the most requests a run may send each host. A guard under every HTTP client counts them across the whole run, redirects and the one retry included, and refuses any over the cap or to a host not listed. It refuses CAIC's hosts always, in runs by hand too. A unit test fails when a package with live tests doesn't use the guard. Runs never overlap (`concurrency`).

Part of the [live source checks workflow](../live-source-checks.md).
