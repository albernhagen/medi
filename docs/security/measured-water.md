# Security: measured SNOTEL water

Covers the measured water step of the `digest` command (MEDI-344, [ADR-0148](../architecture/adr/0148-measured-snotel-water.md)): `apps/api/cmd/digest/water.go`, `apps/api/internal/measuredwater` and its Firestore adapter `firestorewater`, and the `GetWaterStations` and `GetDailyDataBatch` calls in `apps/api/internal/providers/snotel`.

## Entry points

In short:

- **Entry point:** Measured SNOTEL water (`digest` command, `measuredWater`, ADR-0148)
- **Who can reach it:** Same as the `digest` command ([daily-digest.md](daily-digest.md))
- **Authn/authz:** Same as the `digest` command ([daily-digest.md](daily-digest.md))
- **Note:** After the emails, once a day: calls USDA SNOTEL (`wcc.sc.egov.usda.gov`) over HTTPS without a key, at most `-awdb-cap` (default 10) calls a run, triplets checked before sending, 2 MB body cap; writes `measuredWater` and `measuredWaterRuns`, which `firestore.rules` deny to clients (R-MEDI-344)

In detail:

| Entry point                                    | Who can reach it                  | Authn/authz                                                              | Note                                                                                                                   |
| ---------------------------------------------- | --------------------------------- | ------------------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------------------------- |
| Outbound calls to `wcc.sc.egov.usda.gov`       | Only the digest process           | HTTPS, no credentials                                                    | 15-second timeout, 8 MB station list cap, 2 MB batch cap, redirects off HTTPS refused; at most `-awdb-cap` calls a run |
| Firestore `measuredWater`, `measuredWaterRuns` | Only the digest's service account | Service account token (emulator admin token locally); rules deny clients | Written with full-document overwrites; no user data, only station triplets, dates and numbers                          |
| Elevation lookup (USGS, Open-Meteo fallback)   | Only the digest process           | As for the forecast (ADR-0061)                                           | Same location service and cache as the emails; the fallback spends from the digest's shared Open-Meteo budget          |

## Mitigations in place

- Every triplet is checked against `<id>:<state>:SNTL` and a batch must hold 1 to 25 before any request; elements are limited to `SNWD`, `WTEQ`, `TOBS` and `PREC`. A changed station list can't add query parameters.
- At most `-awdb-cap` AWDB calls a run (default 10, refused outside 1 to 50 before anything is built), and the step runs once a day after a complete run, so 9 morning runs don't repeat it.
- Readings that are null, not finite or below 0 are missing, never 0. A body over the cap or that doesn't decode skips its stations.
- The step runs after the emails with its own 45-second limit; its failures are logged and never change the digest's report or exit code.
- Logs carry station triplets and area points rounded to 2 decimals (about 1 km), never an email; a person is named by the digest's short hash.

## Open risks

| ID           | Risk                                                                                                                                                                                                             | Severity | Status | Owner | Mitigation / next step                                                                    |
| ------------ | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ----------------------------------------------------------------------------------------- |
| R-MEDI-344   | The tests use hand-written AWDB samples in the shape of the existing fixtures, because the build sandbox can't reach the source; a change in how AWDB answers a batch shows as skipped stations, not as an error | low      | open   | Andy  | Run the snotel integration tests (`-tags integration`) and check the first prod run's log |
| R-MEDI-344-2 | An area's elevation from the Open-Meteo fallback can be hundreds of feet off on steep ground, so it can match a station a better elevation would rule out, or miss one                                           | low      | open   | Andy  | Accepted: the next complete-run day uses USGS again; the stored day names its station     |
