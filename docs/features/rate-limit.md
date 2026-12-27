# Per-user rate limit

The API answers at most 60 requests a minute per signed-in user. This stops one account from running up Claude or Open-Meteo use before more people are invited (R3, R-MEDI-95 in the threat model).

## Product

- Each signed-in user has a count of requests in a one-minute window. The window starts at that user's first request.
- Past the limit the API answers HTTP 429 with `{"error": "...", "code": "rate_limited"}` and a `Retry-After` header in whole seconds until the window ends. The handler does not run.
- Around a window's end a user can send up to twice the limit within a few seconds; the daily caps bound the cost ([ADR-0093](../architecture/adr/0093-per-user-rate-limit-in-memory.md)).
- Other users are not affected. When the window ends, the user is served again.
- `GET /health`, `GET /ping` and, on a developer machine, `/swagger` have no limit. Requests that fail sign-in are not counted: the limit sits after the sign-in check and keys on the Firebase user ID.
- Every signed-in route shares one limit. Routes that call Claude have no lower limit yet.

## Settings

| Variable                   | Default | Meaning                                                   |
| -------------------------- | ------- | --------------------------------------------------------- |
| `MEDI_RATELIMIT_PERMINUTE` | `60`    | Requests per user per minute; above 0 (startup refuses 0) |

## How it works

`internal/ratelimit` keeps a count and a reset time per user ID in memory. It is correct only with one API instance (Cloud Run max instances 1); a restart clears the counts. An entry is dropped once its window has ended, swept at most once a minute, so memory holds only users seen in the last two minutes. `cmd/api` adds the `rateLimit` middleware to the `signedIn` group after `requireSignIn`.

Tests use an injected clock: `internal/ratelimit/ratelimit_test.go`, `cmd/api/ratelimit_test.go`.
