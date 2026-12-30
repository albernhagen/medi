# Security: raw against adjusted water report

Covers the `waterreport` command (MEDI-359, [ADR-0207](../architecture/adr/0207-held-out-report-for-the-water-factor.md)): `apps/api/cmd/waterreport`, `apps/api/internal/waterfactor/holdout.go` and the reads it added to four Firestore adapters.

No new trust boundary: it reads Firestore with a person's own Google token, as the `invite` command does.

## Entry points

| Entry point           | Who can reach it                             | Authn/authz                                                                      | Note                                                                                                                  |
| --------------------- | -------------------------------------------- | -------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| `waterreport` command | Whoever runs it with a token for the project | `GOOGLE_OAUTH_ACCESS_TOKEN` (the person's gcloud token); emulator: admin `owner` | Needs `-project`; refuses demo-/real mix-ups; not in the API image and has no route                                   |
| Outbound: Firestore   | The command                                  | That token, over HTTPS                                                           | Reads `waterFactors`, `measuredWater`, `forecastRecords` and `forecastBackfill`; writes nothing; no other host called |

## Mitigations in place

- Tests check that a run writes nothing, calls no host but Firestore, and that the command imports no Open-Meteo, station or location client.
- Reads are bounded: 500 locations, 5 minutes a run, 5 seconds and 1 MB a call.
- The token is never printed, and errors carry no address or answer body.
- The output holds rounded saved locations (about 1 km), station ids and water, and no email or user ID. The runbook says not to post it publicly.
