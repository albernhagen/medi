---
last_run: 2026-12-21
result: pass
---

# System security review coverage

Written by CI after each system security review (AI-493: coverage proof), from the agent's own Read calls; the agent never edits it. A run below a floor fails and opens no PR.

- Changed since: `fa12fbdb` (last merged review)
- Files read in total: 33
- Agent session: success, 49 turns
- Run: https://github.com/albernhagen/medi/actions/runs/50908977840

| Scope                                                 | Required | Read | Coverage | Floor |
| ----------------------------------------------------- | -------- | ---- | -------- | ----- |
| Security area files (`docs/security/*.md`)            | 1        | 1    | 100%     | 100%  |
| Risk files not closed                                 | 0        | 0    | 100%     | 100%  |
| Entry points (routes, auth, workflows, IAM Terraform) | 15       | 15   | 100%     | 100%  |
| Security-relevant files changed since the last review | 1        | 1    | 100%     | 80%   |

<!-- system-review-record
{"version":1,"coverage":[{"scope":"areas","label":"Security area files (`docs/security/*.md`)","required":1,"read":1,"floor":1},{"scope":"openRisks","label":"Risk files not closed","required":0,"read":0,"floor":1},{"scope":"entryPoints","label":"Entry points (routes, auth, workflows, IAM Terraform)","required":15,"read":15,"floor":1},{"scope":"changed","label":"Security-relevant files changed since the last review","required":1,"read":1,"floor":0.8}],"openRisks":[],"openRisksTotal":0,"openRisksBySeverity":{"critical":0,"high":0,"medium":0,"low":0}}
-->
