---
version: 2
last_reviewed: 2026-12-08
reviewed_by: system security review
---

# Threat model

Living doc. Update it in the same PR whenever you add or change a trust boundary, entry point, credential, or IAM grant. The per-PR security review reads it.

Severity: `critical` (exploitable now, big blast radius) · `high` (exploitable with modest effort, or big blast radius) · `medium` (needs an unlikely precondition) · `low` (defense in depth).

## Assets

| Asset               | Where                                    | Why it matters                             |
| ------------------- | ---------------------------------------- | ------------------------------------------ |
| Repo `main` branch  | GitHub                                   | Code that ships                            |
| Review token        | Actions secret `CLAUDE_CODE_OAUTH_TOKEN` | Quota theft; tied to the owner's account   |
| `agent` environment | GitHub (`agent-run.yml`)                 | Holds the executor's Claude token (AI-106) |

## Trust boundaries and entry points

| Entry point                                                                      | Who can reach it                                       | Authn/authz                                                                                         | Note                                                                                   |
| -------------------------------------------------------------------------------- | ------------------------------------------------------ | --------------------------------------------------------------------------------------------------- | -------------------------------------------------------------------------------------- |
| GitHub Actions on `pull_request`                                                 | Anyone who can push a branch here                      | Workflows run the PR's own caller files                                                             | Fork PRs get no secrets                                                                |
| Review agents                                                                    | PR diff (untrusted)                                    | Read/Glob/Grep only; procedures from the pinned baseline                                            | Prompt injection in the diff is itself a finding                                       |
| `agent-run.yml` (`workflow_dispatch`)                                            | Control plane (dispatches with a run ID); repo writers | OIDC to the control plane; calls platform `claude-executor.yml@main` (unpinned by design, ADR-0096) | Passes `CLAUDE_CODE_OAUTH_TOKEN` and `ANTHROPIC_API_KEY`; concurrency per run ID       |
| `system-security-review.yml` (cron, dispatch)                                    | Schedule; repo writers                                 | Calls platform `system-security-review-run.yml@main` with `id-token: write`, `pull-requests: write` | 60 min / 400 turn cap; edits `docs/security/` only                                     |
| `check-time.yml` (`workflow_run`)                                                | Same-repo runs only                                    | Default-branch code; `checks: write`, `actions: read`                                               | Reads job names and times as data                                                      |
| `repeated-problems.yml`, `*-review-record` jobs                                  | PR events (no fork OIDC)                               | Base-commit script only; `id-token: write` to `ai.andybernhagen.com`                                | OIDC never shares a job with PR code                                                   |
| `dependabot-auto-merge.yml`                                                      | Dependabot PRs from this repo                          | Base-branch action; `contents: write`, `pull-requests: write`                                       | Patch and 1.0+ minor only (ADR-0042)                                                   |
| `security-scans.yml`, `secret-scan.yml`, `ci.yml`, `e2e.yml`, `release-note.yml` | PRs, pushes to `main`, weekly cron                     | Read-only tokens (`ci.yml` trim job: `issues: write`, main only)                                    | No `pull_request_target`; all actions pinned to SHAs, except the platform `@main` refs |
| Web portal (planned, ADR-0001)                                                   | Internet                                               | Firebase / Google sign-in, invite-only allowlist                                                    | Every route except sign-in requires a session                                          |
| Third-party data (planned)                                                       | Open-Meteo, NWS, avalanche.org                         | Outbound only; responses are untrusted input                                                        | Validate and bound responses before use                                                |
| AI summary (planned)                                                             | Forecast text fed to Claude                            | Server-side only; no tools for the model                                                            | Forecast text is untrusted (prompt injection)                                          |

## Credentials and identities

| Credential                | Holder                                                          | Scope                                                                                            |
| ------------------------- | --------------------------------------------------------------- | ------------------------------------------------------------------------------------------------ |
| `CLAUDE_CODE_OAUTH_TOKEN` | Actions secret                                                  | Model requests only                                                                              |
| `ANTHROPIC_API_KEY`       | Actions secret                                                  | Optional executor credential (`api_key` mode of `agent-run.yml`); spend is uncapped by this repo |
| Actions OIDC token        | Review-record, repeated-problems, agent-run, system-review jobs | Control-plane callbacks only                                                                     |
| Claude API key (planned)  | GCP Secret Manager                                              | Summaries; spend capped (~$5/month)                                                              |
| Firebase config (planned) | Web portal                                                      | Auth for invite-only users                                                                       |

## Mitigations in place

- Project baseline: `main` ruleset, required checks, secret scanning + push protection, Dependabot, read-only default workflow token, actions pinned to SHAs.

## Open risks

| ID  | Risk                                                                                                                                                                           | Severity | Status  | Owner | Mitigation / next step                                                                                                             |
| --- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | -------- | ------- | ----- | ---------------------------------------------------------------------------------------------------------------------------------- |
| R1  | Untrusted forecast or discussion text steers the AI summary                                                                                                                    | medium   | planned | Andy  | Give the model no tools; treat output as display text only                                                                         |
| R2  | Invite-only check missed on a route exposes the portal                                                                                                                         | medium   | planned | Andy  | Enforce the allowlist in one middleware; test unauthenticated access                                                               |
| R3  | `main` ruleset drifts from the baseline: `e2e` and `release-note` (and `scans`) are not required checks; `codeql`/`check` names differ; bypass actors unreadable without admin | medium   | open    | Andy  | Re-apply `platform/baseline/github/` ruleset (or update the baseline); confirm bypass actors as admin (found 2026-12-08)           |
| R4  | Workflows call platform actions and workflows at `@main` (`agent-run`, `system-security-review`, e2e, review actions): a platform change runs here with secrets and OIDC       | medium   | open    | Andy  | Accepted by design for `agent-run.yml` (ADR-0096, control plane checks `job_workflow_ref`); pin the others to a tag where possible |
| R5  | `ANTHROPIC_API_KEY` is passed to the executor with no cap set in this repo                                                                                                     | low      | open    | Andy  | Cap spend on the key's account; prefer `subscription` credential; keep the secret in the `agent` environment                       |
