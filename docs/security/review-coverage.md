---
last_run: 2026-12-28
result: pass
---

# System security review coverage

Written by CI after each system security review (AI-493: coverage proof), from the agent's own Read calls; the agent never edits it. A run below a floor fails and opens no PR.

- Changed since: `4f2ec63a` (last merged review)
- Files read in total: 170
- Agent session: success, 210 turns
- Changed files over the 120-file cap (least churn, not required): 183
- Run: https://github.com/albernhagen/medi/actions/runs/52410460806

| Scope                                                 | Required | Read | Coverage | Floor |
| ----------------------------------------------------- | -------- | ---- | -------- | ----- |
| Security area files (`docs/security/*.md`)            | 31       | 31   | 100%     | 100%  |
| Risk files not closed                                 | 0        | 0    | 100%     | 100%  |
| Entry points (routes, auth, workflows, IAM Terraform) | 24       | 24   | 100%     | 100%  |
| Security-relevant files changed since the last review | 120      | 99   | 82%      | 80%   |

Not read (21):

- changed: apps/api/internal/avalanche/forecast_states_test.go
- changed: apps/api/internal/avalanche/regional_test.go
- changed: apps/api/internal/avalanche/reports_test.go
- changed: apps/api/internal/avalanche/service_canada_test.go
- changed: apps/api/internal/digest/firestoresends/firestoresends_test.go
- changed: apps/api/internal/digest/firestoresent/firestoresent_test.go
- changed: apps/api/internal/digest/regional_test.go
- changed: apps/api/internal/location/cache_test.go
- changed: apps/api/internal/providers/avcan/client_test.go
- changed: apps/api/internal/providers/openmeteo/cache_test.go
- changed: apps/api/internal/providers/openmeteo/elevation_test.go
- changed: apps/api/internal/providers/openmeteo/model_values_test.go
- changed: apps/api/internal/summary/builder_test.go
- changed: apps/api/internal/summary/firestorecalls/firestorecalls_test.go
- changed: apps/api/internal/summary/fixtures_test.go
- changed: apps/api/internal/weather/ensemble_test.go
- changed: apps/api/internal/weather/service_missing_values_test.go
- changed: apps/api/internal/weather/service_providers_test.go
- changed: apps/api/internal/weather/service_test.go
- changed: apps/api/internal/weather/today_test.go
- changed: apps/api/internal/weather/townforecast_test.go

<!-- system-review-record
{"version":1,"coverage":[{"scope":"areas","label":"Security area files (`docs/security/*.md`)","required":31,"read":31,"floor":1},{"scope":"openRisks","label":"Risk files not closed","required":0,"read":0,"floor":1},{"scope":"entryPoints","label":"Entry points (routes, auth, workflows, IAM Terraform)","required":24,"read":24,"floor":1},{"scope":"changed","label":"Security-relevant files changed since the last review","required":120,"read":99,"floor":0.8}],"openRisks":[],"openRisksTotal":0,"openRisksBySeverity":{"critical":0,"high":0,"medium":0,"low":0}}
-->
