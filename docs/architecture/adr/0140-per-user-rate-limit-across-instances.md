---
title: Each API instance allows its share of the per-user rate limit
status: proposed
date: 2026-12-29
---

# ADR-0140: Each API instance allows its share of the per-user rate limit

Supersedes the one-instance decision of [ADR-0093](0093-per-user-rate-limit-in-memory.md). The rest of ADR-0093 stands: a fixed one-minute window per Firebase user ID, 60 by default, 429 `rate_limited` with `Retry-After`, counts in memory.

## Context

Medi should be able to run more than one copy (instance) of its API on Cloud Run. ADR-0093 counts each user's requests in one instance's memory, so with 3 instances a user could get 3 times the limit. A count in Firestore would cost a write per request, and the free tier allows 20,000 writes a day (ADR-0093). The ticket's bound: with up to 3 instances, never more than twice the per-minute limit for one user in any minute.

## Decision

- **Split the limit.** Each instance allows `MEDI_RATELIMIT_PERMINUTE / MEDI_RATELIMIT_MAXINSTANCES` requests per user per minute, rounded down (`ratelimit.PerInstance`). The defaults are 60 and 3, so each instance allows 20. Andy chose this over raising the total to 180.
- **No shared storage.** Nothing is read or written per request. Each instance keeps its own counts, so an instance always limits its users, whatever happens to Firestore or the other instances.
- **The bound.** In one fixed window the instances together allow at most 3 × 20 = 60. Any 60 seconds overlaps at most two windows of each instance, so at most 120, twice the limit. Unit tests check both a steady stream and the worst burst at a window's end.
- **Startup checks.** `MEDI_RATELIMIT_MAXINSTANCES` must be from 1 to 100, and the limit must be at least the instance count, so every instance allows at least 1.

Rejected: counting in Firestore in batches. It needs a flush loop, a merge rule and a fallback when Firestore fails, and still lets a user past the limit between flushes. The split meets the bound with one division.

## Other counts and caches the API keeps in memory

Each is safe with 3 instances for the reason given.

| What                                                                                                                                                      | Where                                       | Why it is safe with 3 instances                                                                                                                                                                                                                                               |
| --------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Open-Meteo daily count, and the shares of it (ensembles, the Areas glance)                                                                                | `internal/providers/openmeteo/budget.go`    | The memory count only stops an instance early. Every call is also spent from the day's total in Firestore (`apiOpenMeteoCalls`), which refuses past the cap or when it can't be read (ADR-0115). A share can let one instance's callers use more of the total, never pass it. |
| Open-Meteo forecast and ensemble answers (3 h, 6 h), failure pause                                                                                        | `internal/providers/openmeteo/cache.go`     | Behind each memory cache, answers are saved in Firestore (`openMeteoAnswers`), so a second instance reuses the first's answer. Any extra call still spends from the shared total.                                                                                             |
| Open-Meteo fallback elevation pause                                                                                                                       | `internal/providers/openmeteo/elevation.go` | A pause only stops calls. Its calls spend from the shared total.                                                                                                                                                                                                              |
| Claude: one call per share key at a time, and the pause after a failed call                                                                               | `internal/summary/store.go`                 | Up to 3 instances may each call once for the same key. Every request counts against the daily cap of 40 in Firestore (`claudeCalls`, ADR-0079), so spend stays under $5 a month. The stored summary is in Firestore and shared.                                               |
| Environment Canada daily request counts                                                                                                                   | `internal/providers/eccc/client.go`         | Lowered from 15,000 to 14,000 town and 14,000 alert requests per instance, so 3 instances send at most 84,000, under the usage policy's 86,400.                                                                                                                               |
| Place search daily outside calls (2,000 per instance)                                                                                                     | `internal/places/places.go`                 | Photon has a fair-use rule with no number. 6,000 a day, about 4 a minute, stays far inside it. Answers are cached 24 h per instance.                                                                                                                                          |
| Invite answers (a yes for 60 s, a no for 5 s)                                                                                                             | `internal/auth/auth.go`                     | Each instance reads Firestore on a miss. A removed invite still works for up to 60 s on each instance, the same as with one.                                                                                                                                                  |
| Google's token signing keys                                                                                                                               | `internal/auth/googlekeys`                  | Each instance fetches them once per Google's cache time. The keys are public and the same everywhere.                                                                                                                                                                         |
| Firestore access tokens from the metadata server                                                                                                          | `internal/firestorerest/metadata.go`        | Each instance gets its own token for the same service account.                                                                                                                                                                                                                |
| Avalanche forecasts and map layer (15 min, 1 h), Avalanche Canada forecasts and reports (30 min), zone outlines (30 min), CAIC Regional Discussion (24 h) | `internal/avalanche`                        | Read-only copies of public data with their own expiry. Three instances make at most 3 times the calls of one, bounded by the cache times, and these sources set no daily cap.                                                                                                 |
| NWS forecast offices and discussions, Environment Canada towns (15 min) and alerts (5 min)                                                                | `internal/weather`                          | Read-only copies of public data. An instance may show a discussion a few minutes older than another's, as one instance already can.                                                                                                                                           |
| Elevations and place names (30 days), snow stations and depths (24 h, 1 h)                                                                                | `internal/location`, `internal/snowpack`    | Values that rarely change. Each instance fills its own cache, a few extra calls at most.                                                                                                                                                                                      |
| Per-user rate limit counts                                                                                                                                | `internal/ratelimit`                        | This ADR.                                                                                                                                                                                                                                                                     |

## Consequences

- With one instance running, as prod is today, a user gets 20 requests a minute, not 60. It guards against a runaway page or script, not normal use; raise `MEDI_RATELIMIT_PERMINUTE` if real use hits it.
- `MEDI_RATELIMIT_MAXINSTANCES` must be at least Cloud Run's maximum instances. Raising the maximum in `infra/prod/services.tf` past 3 needs this setting raised first, or the bound no longer holds.
- A restart clears the counts, as before.
- The Environment Canada caps change ADR-0053's 15,000 to 14,000.
