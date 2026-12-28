# Per-user rate limit: security notes

Feature: [rate-limit.md](../features/rate-limit.md). Decision: [ADR-0093](../architecture/adr/0093-per-user-rate-limit-in-memory.md).

## Risks

| ID           | Risk                                                                                                                | Severity | Status    | Control                                                                                                                                                                             |
| ------------ | ------------------------------------------------------------------------------------------------------------------- | -------- | --------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-199   | One invited account sends enough requests to run up Claude or Open-Meteo use (R3, R-MEDI-95)                        | medium   | mitigated | 60 requests a minute per Firebase user ID, then 429 `rate_limited`; the Claude and Open-Meteo daily caps still apply                                                                |
| R-MEDI-199-2 | Counts live in one instance's memory: a second instance or a restart gives a user a fresh allowance                 | low      | open      | 2026-12-28: `infra/prod/services.tf` sets 1 instance at most and a plan test checks it; a restart (scale to zero) still resets the count. Move to shared counters before raising it |
| R-MEDI-199-3 | Requests without a valid sign-in are not limited here, so the sign-in check (token and invite reads) is unprotected | low      | open      | Out of scope for MEDI-199. In prod only `medi-web` can call the API (Cloud Run IAM), so these requests come through the web server, which has no limit of its own (R3)              |

## Notes

- The key is the verified user ID, never a header the caller sets.
- Memory is bounded: entries older than one window are removed, and only invited users reach the limiter.
