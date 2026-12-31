# Security: water forecast history backfill

Covers the backfill step of the `digest` command (MEDI-356, [ADR-0182](../architecture/adr/0182-previous-runs-backfill.md)): `apps/api/cmd/digest/backfill.go`, `apps/api/internal/digest/backfill`, its Firestore adapter `firestorebackfill`, the share's count in `firestoreopenmeteo`, and `GetBackfillRuns` in `apps/api/internal/providers/openmeteo`.

No new trust boundary: the digest job already calls Open-Meteo's forecast hosts and Firestore with its service account, and the API already calls the Previous Runs host. The digest job now calls that host too.

## Entry points

| Entry point                                            | Who can reach it                  | Authn/authz                                                                                                                                                                | Note                                                                                                 |
| ------------------------------------------------------ | --------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------- |
| Outbound calls to `previous-runs-api.open-meteo.com`   | Only the digest process           | HTTPS, no credentials                                                                                                                                                      | Same client, timeout and body cap as the forecast; span checked to at most 70 days before any call   |
| Firestore `forecastBackfill`, `backfillOpenMeteoCalls` | Only the digest's service account | Service account token (emulator admin token locally); rules deny clients. The [water factor report](water-factor-report.md) reads `forecastBackfill` with a person's token | No user data: a rounded point, an elevation, dates and numbers; the count is one integer per UTC day |

## Mitigations in place

- Spending is capped twice: 300 weighted calls a UTC day for the backfill, counted in Firestore across runs, inside the digest's 1,500. When either count can't be read or written, no call is made.
- A point is fetched at most once after it succeeds; failures retry on a later run, still under the cap.
- The step has 45 seconds and runs after the emails; its failures are logged and never change the digest's report or exit code.
- Document IDs are built from rounded numbers and checked with `firestorerest.ValidDocumentID`.
- Logs carry the rounded point (about 1 km), never an email.

## Open risks

| ID         | Risk                                                                                                                                                                                                                | Severity | Status | Owner | Mitigation / next step                                             |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------------ |
| R-MEDI-356 | The tests use a hand-written Previous Runs answer, because the build sandbox can't reach Open-Meteo; if Open-Meteo has no `_day4` to `_day6` columns for some model, that model and lead are left out with no error | low      | open   | Andy  | Check the first prod run's log and one `forecastBackfill` document |
