# Per-user rate limit

The API answers at most 60 requests a minute per signed-in user, however many API instances run (up to 3 by default). This stops one account from running up Claude or Open-Meteo use before more people are invited (R3, R-MEDI-95 in the threat model).

## Product

- Each signed-in user has a count of requests in a one-minute window on each API instance. The window starts at that user's first request to that instance.
- Each instance allows its share: the limit divided by the most instances that may run, rounded down. With the defaults that is 20 a minute per instance, so 3 instances together allow 60 ([ADR-0140](../architecture/adr/0140-per-user-rate-limit-across-instances.md)). With one instance running, a user gets 20.
- Past the limit the API answers HTTP 429 with `{"error": "...", "code": "rate_limited"}` and a `Retry-After` header in whole seconds until the window ends. The handler does not run.
- Around a window's end a user can send up to twice the limit within a few seconds, never more in any minute; the daily caps bound the cost ([ADR-0093](../architecture/adr/0093-per-user-rate-limit-in-memory.md)).
- Other users are not affected. When the window ends, the user is served again.
- `GET /health`, `GET /ping` and, on a developer machine, `/swagger` have no limit. Requests that fail sign-in are not counted: the limit sits after the sign-in check and keys on the Firebase user ID.
- Every signed-in route shares one limit. Routes that call Claude have no lower limit yet.

## Settings

| Variable                      | Default | Meaning                                                                                                                          |
| ----------------------------- | ------- | -------------------------------------------------------------------------------------------------------------------------------- |
| `MEDI_RATELIMIT_PERMINUTE`    | `60`    | Requests per user per minute across every instance; at least `MEDI_RATELIMIT_MAXINSTANCES` (startup refuses less)                |
| `MEDI_RATELIMIT_MAXINSTANCES` | `3`     | The most API instances that may run at once, 1 to 100. Keep it at or above Cloud Run's maximum instances, or the limit is passed |

## How it works

`internal/ratelimit` keeps a count and a reset time per user ID in memory. `ratelimit.PerInstance` works out each instance's share, and `cmd/api` builds the limiter with it. Nothing is read or written in shared storage, so each instance limits its users even when Firestore is down; a restart clears that instance's counts. An entry is dropped once its window has ended, swept at most once a minute, so memory holds only users seen in the last two minutes. `cmd/api` adds the `rateLimit` middleware to the `signedIn` group after `requireSignIn`.

Tests use an injected clock: `internal/ratelimit/ratelimit_test.go` (including 3 instances: a steady stream and the worst burst stay within twice the limit in any minute), `cmd/api/ratelimit_test.go`.
