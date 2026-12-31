# Per-user rate limit: security notes

Feature: [rate-limit.md](../features/rate-limit.md). Decisions: [ADR-0093](../architecture/adr/0093-per-user-rate-limit-in-memory.md), [ADR-0140](../architecture/adr/0140-per-user-rate-limit-across-instances.md), [ADR-0172](../architecture/adr/0172-per-user-rate-limit-sized-from-page-requests.md).

## Risks

| ID           | Risk                                                                                                                    | Severity | Status    | Control                                                                                                                                                                                                                  |
| ------------ | ----------------------------------------------------------------------------------------------------------------------- | -------- | --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| R-MEDI-199   | One invited account sends enough requests to run up Claude or Open-Meteo use (R3, R-MEDI-95)                            | medium   | mitigated | 140 requests a minute per Firebase user ID (ADR-0315), then 429 `rate_limited`; the Claude and Open-Meteo daily caps still apply                                                                                         |
| R-MEDI-199-2 | Counts live in each instance's memory: a restart gives a user a fresh allowance on that instance                        | low      | mitigated | Each instance allows only its share (limit / `MEDI_RATELIMIT_MAXINSTANCES`), so with any number of instances up to the setting (1 by default, as prod runs) a user gets at most twice the limit in any minute (ADR-0140) |
| R-MEDI-278   | `MEDI_RATELIMIT_MAXINSTANCES` set below Cloud Run's maximum instances: the instances together allow more than the limit | low      | open      | The setting's docs and ADR-0140 say to raise it before raising the instance limit in Terraform; the daily caps still bound cost                                                                                          |
| R-MEDI-199-3 | Requests without a valid sign-in are not limited here, so the sign-in check (token and invite reads) is unprotected     | low      | open      | Out of scope for MEDI-199; Cloud Run's own limits apply                                                                                                                                                                  |

## Notes

- The key is the verified user ID, never a header the caller sets.
- No shared storage is read per request, so a Firestore outage can't turn the limit off.
- Memory is bounded: entries older than one window are removed, and only invited users reach the limiter.
