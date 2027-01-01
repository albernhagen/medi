---
title: The owner's Claude reads Medi's production logs through a tool on the API
status: proposed
date: 2027-01-01
---

# ADR-0943: The owner's Claude reads Medi's production logs through a tool on the API

Adds to [ADR-0333](0333-mcp-sign-in-for-claude.md) (Claude's sign-in) and [ADR-0376](0376-claude-can-add-an-area-and-owner-tools-have-their-own-server.md) (the owner's tools).

## Context

Agents that look into a problem need the production log, and Andy had to look up each line by hand. Claude's sessions have no Google Cloud account. The repo is public, so a GitHub workflow that prints logs would publish them. Claude already has a signed-in way into Medi, which checks the invite list on every call. On 2026-12-31 Andy allowed read-only access to the production logs.

## Decision

- **One tool, `read_logs`, for the owner only.** It is registered with `addOwnerMCPTools`, so for anyone else it doesn't exist, and it checks the account again.
- **The API's own account reads the logs.** `medi-api` gets `roles/logging.viewer` on the project and nothing wider. There is no new account and no key.
- **Only Medi's services.** The caller names one of Medi's Cloud Run services or jobs, from a list in the code. The search asks for Cloud Run's own logs of that one. Google's audit logs, which the role also covers, are not asked for and are dropped if they ever come.
- **The port has one method, and it reads.** `prodlogs.Source` returns a page of entries. The adapter calls `entries.list` over REST, as Medi's other Google calls do.
- **Medi decides what is shown, not the log.** `internal/prodlogs` hides emails, callers' addresses, request headers, URL queries, tokens and sign-in codes. When a rule can't tell, it hides. A request line is built from its method, path, status and duration alone.
- **Medi checks each line again.** Cloud Logging narrows the search by text and severity. Medi then looks for the text in what it shows, so nobody can use the filter to guess at a hidden value.
- **A line's own level counts.** The API writes `level` in its JSON, which Cloud Logging doesn't read as a severity. The tool takes it from the line. A line with no level anywhere is always returned, as `UNKNOWN`.
- **Caps:** 48 hours, 200 lines, five requests to Cloud Logging and 45 seconds for one call. The endpoint's 60 calls a minute hold too. The answer says when it was cut or when the search didn't finish.

## Alternatives

- **A GitHub workflow that prints the logs:** the repo is public, so its output would be too.
- **A Google account for Claude's sessions:** a key to hand out and replace, with no invite list or hidden values in between.
- **A narrower role, a log view for Cloud Run's logs only:** it would keep the audit logs out of the account's reach. It needs a log view and a conditional grant, and Andy agreed to one role. It is the next step if the risk grows ([R-MEDI-904](../../security/risks/R-MEDI-904.md)).
- **Make the API write `severity` in its logs:** one rule less here, but it does nothing for lines already written or for the web server's.
- **Google's Go client for logging:** a new dependency that can also write and delete.

## Consequences

- Log lines reach Anthropic and the chat when the owner asks for them.
- A flaw in the API could reach the project's logs as well as the database.
- Some harmless values are hidden too, such as long random IDs.
- A new Cloud Run service or job has to be added to `prodlogs.Services`. A test compares the list with `infra/prod`.
