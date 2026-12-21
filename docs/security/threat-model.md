---
version: 3
last_reviewed: 2026-12-21
reviewed_by: system security review
---

# Threat model

Living doc. Update it in the same PR whenever you add or change a trust boundary, entry point, credential, or IAM grant. The per-PR security review reads it.

Severity: `critical` (exploitable now, big blast radius) · `high` (exploitable with modest effort, or big blast radius) · `medium` (needs an unlikely precondition) · `low` (defense in depth).

## Assets

| Asset              | Where                                    | Why it matters                           |
| ------------------ | ---------------------------------------- | ---------------------------------------- |
| Repo `main` branch | GitHub                                   | Code that ships                          |
| Review token       | Actions secret `CLAUDE_CODE_OAUTH_TOKEN` | Quota theft; tied to the owner's account |

## Trust boundaries and entry points

| Entry point                                    | Who can reach it                                               | Authn/authz                                                                  | Note                                                         |
| ---------------------------------------------- | -------------------------------------------------------------- | ---------------------------------------------------------------------------- | ------------------------------------------------------------ |
| GitHub Actions on `pull_request`               | Anyone who can push a branch here                              | Workflows run the PR's own caller files                                      | Fork PRs get no secrets                                      |
| Review agents                                  | PR diff (untrusted)                                            | Read/Glob/Grep only; procedures from the pinned baseline                     | Prompt injection in the diff is itself a finding             |
| Web portal (`apps/web`, ADR-0001)              | Not deployed yet; Next.js scaffold, one static page            | None yet; planned Firebase / Google sign-in, invite-only                     | Every route except sign-in must require a session            |
| Go API (`apps/api`, ADR-0006)                  | Not deployed yet (local only); binds `:8080` on all interfaces | None: `GET /ping`, `GET /location/forecast-point`, `GET /swagger/*`          | Needs auth, caps and timeouts before any public deploy (R3)  |
| Actions: `agent-run`, `system-security-review` | Dispatch (control plane, repo writers) or schedule             | Call platform workflows at `@main`; OIDC `id-token: write`                   | Secrets passed by name; platform code is trusted (R5)        |
| Actions: `dependabot-auto-merge`               | Dependabot's own pushes to a same-repo PR touching npm files   | `contents: write`, `pull-requests: write`; runs the base commit's action     | Merges npm patches and 1.0+ minors once required checks pass |
| Actions: `check-time`, `context-budget-trim`   | Hourly schedule or dispatch; push to `main`                    | `checks: write` + `actions: read`; `issues: write`; default-branch code only | No PR code runs with these tokens                            |
| Third-party data (planned)                     | Open-Meteo, NWS, avalanche.org, USGS, OpenStreetMap            | Outbound only; responses are untrusted input                                 | Validate and bound responses before use                      |
| AI summary (planned)                           | Forecast text fed to Claude                                    | Server-side only; no tools for the model                                     | Forecast text is untrusted (prompt injection)                |

## Credentials and identities

| Credential                | Holder                                                               | Scope                                                                                                                                                                                                                         |
| ------------------------- | -------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `CLAUDE_CODE_OAUTH_TOKEN` | Actions secret                                                       | Model requests only                                                                                                                                                                                                           |
| `ANTHROPIC_API_KEY`       | Actions secret                                                       | Passed to `agent-run` (api_key mode); model requests only                                                                                                                                                                     |
| Actions OIDC token        | `agent-run`, review-record and repeated-problems jobs, system review | Control-plane callbacks; record jobs check out the base commit only                                                                                                                                                           |
| Workflow `GITHUB_TOKEN`   | Each job, set per job (default none or read)                         | Write only in: review jobs (`pull-requests`), `dependabot-auto-merge` (`contents`, `pull-requests`), `check-time` (`checks`), `context-budget-trim` (`issues`), `codeql` (`security-events`), system review (`pull-requests`) |
| Claude API key (planned)  | GCP Secret Manager                                                   | Summaries; spend capped (~$5/month)                                                                                                                                                                                           |
| Firebase config (planned) | Web portal                                                           | Auth for invite-only users                                                                                                                                                                                                    |

## Mitigations in place

- Project baseline: `main` ruleset, required checks, secret scanning + push protection, Dependabot, read-only default workflow token, actions pinned to SHAs.
- Jobs holding a write token or OIDC check out the base commit or the default branch, never PR code; no workflow uses `pull_request_target`.
- `CODEOWNERS` keeps `.github/`, `AGENTS.md` and `infra/` for Andy to merge.
- Dependabot: 7-day cooldown, at most 5 open PRs per ecosystem; Actions and major updates wait for Andy.
- Note (2026-12-21): platform action pins span three baseline commits (`1a42244`, `d80ab10`, `fc9c447`) while `.andy/baseline.json` records `b992ac9`. All are SHAs; a fix in a platform action reaches a caller only when its pin moves.

## Open risks

| ID  | Risk                                                                                                                                                                                                                                                                                                                                                                                                                              | Severity                  | Status  | Owner | Mitigation / next step                                                                                                    |
| --- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------- | ------- | ----- | ------------------------------------------------------------------------------------------------------------------------- |
| R1  | Untrusted forecast or discussion text steers the AI summary                                                                                                                                                                                                                                                                                                                                                                       | medium                    | planned | Andy  | Give the model no tools; treat output as display text only                                                                |
| R2  | Invite-only check missed on a route exposes the portal                                                                                                                                                                                                                                                                                                                                                                            | medium                    | planned | Andy  | Enforce the allowlist in one middleware; test unauthenticated access                                                      |
| R3  | Go API has no auth, rate limit, or outbound timeout; each `/location/forecast-point` call makes two uncached third-party calls (USGS, Nominatim) on `http.Client{}` with no timeout, so a public deploy lets anyone exhaust goroutines or get our IP banned                                                                                                                                                                       | medium (high once public) | open    | Andy  | Put behind the portal session; add per-client rate limit, client timeouts, response size caps and a cache before deploy   |
| R4  | Live GitHub settings differ from baseline or can't be checked. 2026-12-21: the check no longer reports the required-check drift seen on 2026-12-15 (old names, `e2e`, `release-note`, `scans`, `codeql` not required); the ruleset's bypass actors are still unreadable (needs admin), so who can bypass `main` protection is unverified; label `ratchet-accepted` is missing (fails closed: no ratchet exception can be granted) | medium                    | open    | Andy  | Andy checks bypass actors with an admin token (want: repository role 5, pull-request mode only); re-apply baseline labels |
| R5  | `agent-run.yml` and `system-security-review.yml` call platform workflows at `@main` (unpinned, by design, ADR-0096) with Claude secrets and OIDC write                                                                                                                                                                                                                                                                            | low                       | open    | Andy  | Keep the platform repo's `main` protected; only these two files may use `@main` for reusable workflows                    |
| R6  | Third-party responses are trusted: weather mapping indexes arrays without length checks (panic, caught by `gin.Recovery`), error bodies are read unbounded and logged, NWS `locationId` goes into a URL path unescaped                                                                                                                                                                                                            | low                       | open    | Andy  | Validate and bound responses; `url.PathEscape` path parts; cap `io.ReadAll` (see Third-party data row)                    |
| R7  | Baseline deviations can't be verified: the 2026-12-21 review had no copy of the control plane's baseline config, so "no deviations" comes from this repo's mirror alone, which anyone who can commit here can edit. A control turned off in the mirror would not show as a deviation                                                                                                                                              | low                       | open    | Andy  | Give the review run the control plane's baseline config for this repo and compare it with the mirror                      |
