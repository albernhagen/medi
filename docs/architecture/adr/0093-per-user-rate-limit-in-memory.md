---
title: The per-user rate limit is counted in memory, for one API instance
status: proposed; its one-instance limit superseded by ADR-0140, its default of 60 by ADR-0172
date: 2026-12-27
---

# ADR-0093: The per-user rate limit is counted in memory, for one API instance

## Context

Before friends use the live site, one account must not be able to send requests without limit (R3, R-MEDI-95). The Claude cap is counted in Firestore because it guards money (ADR-0079). This limit guards against a runaway page or script, runs on every request, and sits on top of the Claude and Open-Meteo daily caps.

## Decision

- **A fixed one-minute window per Firebase user ID**, 60 requests by default (`MEDI_RATELIMIT_PERMINUTE`), after the sign-in check. Past it the API answers 429 `rate_limited` with `Retry-After`.
- **Counts live in memory** (`internal/ratelimit`). A Firestore count would add a read and a write to every request and use up the free tier's daily writes.
- **One instance.** The count is right only when one API instance runs. The API is not deployed yet. The prod Terraform, which is in its own pull request and must merge before the first deploy, sets the API's maximum to 1 and has a plan test that fails if it is raised. The Open-Meteo cap has the same limit.
- **Bursts are accepted.** Around a window's end a user can send up to twice the limit within seconds. The daily caps bound what that can cost.

## Consequences

- A restart clears the counts.
- To run more than one instance, move this count and the Open-Meteo cap to shared storage first.
- Requests that fail sign-in are not limited here. In prod, Cloud Run refuses every caller but the web service before the API sees the request.
