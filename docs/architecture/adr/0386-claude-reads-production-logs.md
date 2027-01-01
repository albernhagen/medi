---
title: Claude reads the production logs for Medi's owner, through the API
status: proposed
date: 2027-01-01
---

# ADR-0386: Claude reads the production logs for Medi's owner, through the API

Adds to [ADR-0333](0333-mcp-sign-in-for-claude.md) (how Claude signs in to Medi), [ADR-0149](0149-the-owner-manages-invites-on-the-site.md) (the owner's account) and [ADR-0376](0376-claude-can-add-an-area-and-owner-tools-have-their-own-server.md) (the owner's tools are on a server of their own).

## Context

Work on Medi often ends with a question that only a line in the production log answers, and until now Andy had to look for it. A Claude session has no Google Cloud identity. The repo is public, so a GitHub workflow that prints logs would publish them. Medi's own endpoint for Claude already signs the owner in and checks the invite list on every call. Andy allowed read-only access on 2026-12-31 (MEDI-904).

## Decision

- **One tool, `read_logs`, for the owner only.** It is registered with `addOwnerMCPTools` (ADR-0376), so for anyone else it is neither listed nor callable. A call from another account gets the protocol's own "unknown tool" error. MEDI-904 first asked for the refusal "only Medi's owner can do this"; Andy changed that on 2026-12-31 to follow ADR-0376. The tool checks the account again before it looks at the input. That check, which would answer with the refusal, is reached only if the tool is ever put on another account's server by mistake.
- **The API's account gets `roles/logging.viewer` on the project** and nothing else new. The role covers more than the tool shows: every log of the project but the data access audit logs. Google's narrower role needs a log view of its own (below).
- **The API asks for only Cloud Run's own logs** of the service or job that was named, from a fixed list, and only for the fields it shows. Caller addresses and browsers never reach it.
- **The text filter stays in the API.** It is compared with each line after private parts are taken out. So query syntax in it has no meaning, and a search can't be used to find out what was taken out.
- **Private parts are replaced by pattern** in `internal/prodlogs/redact.go`: email and IP addresses, URL queries, request headers, tokens, keys, codes, and the coordinates of a place someone looked up or saved. When in doubt it takes out too much.
- **Limits:** 48 hours and 200 lines a call, 10 pages of 1,000 entries, 20 seconds of paging, and one search at a time in the API.

## Alternatives

- **A log bucket with only Medi's service logs, and a grant on its view.** The role would then cover only what the tool shows. It needs a bucket, a log sink and a view, and old lines would not be in it. Worth doing if the project ever holds logs that are more private.
- **Send the text filter to Google.** Faster on a busy service. But Google would also search fields that the tool hides, and would miss text that the tool puts together, such as `GET /forecast 503`.
- **Write the level in Cloud Logging's own field.** The API writes `level`, which Cloud Logging doesn't read as a severity. Changing it is a small follow-up that would let Google do more of the filtering. The tool has to read old lines and the jobs' plain text either way.
- **A GitHub workflow that prints logs.** Public, so refused.

## Consequences

- A bug in the API, or a stolen owner token for Claude, can now reach log lines ([R-MEDI-904](../../security/risks/R-MEDI-904.md)).
- A search that matches few lines in a busy 48 hours can stop early. The answer says so and gives the time to go on from.
- A new Cloud Run service or job must be added to `internal/prodlogs`. A test compares that list with `infra/prod`.
- Until Andy approves the Terraform apply, the tool answers that Medi has no access yet.
