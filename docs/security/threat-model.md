---
version: 4
last_reviewed: 2026-12-26
reviewed_by: MEDI-99 build
---

# Threat model

Sign-in, invite list and areas risks, each traced to its test or control: [sign-in-risk-register.md](sign-in-risk-register.md).

Living doc: the scope, trust boundaries, credentials and severity scale, which rarely change. The per-PR security review reads it with the other files in this folder.

**Entry points and open risks are not listed here** (`docs/shared-docs.test.mjs` fails if they are). Each feature's are in its own file in this folder, `docs/security/<feature>.md`, under "Entry points" and "Open risks" (in a few, "Risks"). A new risk gets its own file in `risks/`, named after its ID. To find an older risk by its ID, search the folder: `grep -rn "| R3 " docs/security`.

When you add or change a trust boundary, entry point, credential or IAM grant, update the docs in the same PR:

- **A new feature:** add `docs/security/<feature>.md` with its entry points and credentials. Don't add a line about it here, so that parallel PRs don't conflict.
- **A change to an existing feature:** update that feature's file.
- **A new risk:** add a risk file, in the format below.
- **Edit this file** only when a boundary below, a shared credential, a project-wide mitigation or the severity scale changes, or to fix a row here.

**Risk file format.** It goes in `docs/security/risks/`, named `R-<TICKET-KEY>.md` (a ticket's second risk: `R-<TICKET-KEY>-2.md`). The weekly security review fails without all of this:

- Front matter: `id` (the file name without `.md`), `severity` (`critical`, `high`, `medium` or `low`), `status` (`open`, `mitigated`, `accepted` or `closed`) and `owner`.
- Then a paragraph starting `**Risk:**` and one starting `**Mitigation / next step:**`.

Severity: `critical` (exploitable now, big blast radius) · `high` (exploitable with modest effort, or big blast radius) · `medium` (needs an unlikely precondition) · `low` (defense in depth).

## Assets

| Asset              | Where                                    | Why it matters                           |
| ------------------ | ---------------------------------------- | ---------------------------------------- |
| Repo `main` branch | GitHub                                   | Code that ships                          |
| Review token       | Actions secret `CLAUDE_CODE_OAUTH_TOKEN` | Quota theft; tied to the owner's account |

## Trust boundaries

- **Browser to web portal:** the only part of Medi on the public internet ([web-portal.md](web-portal.md)). Without an account it shows sign-in and one marketing page with no user data ([public-marketing-page.md](public-marketing-page.md)).
- **Web server to Go API:** the API is private in prod, and it checks the user on every route but the health checks ([go-api.md](go-api.md)).
- **Medi to outside services:** every response is untrusted input ([go-api.md](go-api.md)).
- **Outside text to an AI model, and the model's answer back:** both are untrusted ([ai-summary.md](ai-summary.md)).
- **GitHub to prod:** pull requests, workflows and review agents ([github-actions.md](github-actions.md)), then deploys and Terraform ([prod-infra.md](prod-infra.md)).
- **A developer's machine:** the local stack has no sign-in on its tools, so its ports stay on 127.0.0.1 ([containers.md](containers.md), [local-emulators.md](local-emulators.md)).

## Credentials and identities

| Credential                  | Holder                                                                                                                                                                                                                                                                                                        | Scope                                                                                                                                                                                                                         |
| --------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `CLAUDE_CODE_OAUTH_TOKEN`   | Actions secret                                                                                                                                                                                                                                                                                                | Model requests only                                                                                                                                                                                                           |
| `ANTHROPIC_API_KEY`         | Actions secret                                                                                                                                                                                                                                                                                                | Passed to `agent-run` (api_key mode); model requests only                                                                                                                                                                     |
| Actions OIDC token          | `agent-run`, review-record and repeated-problems jobs, system review                                                                                                                                                                                                                                          | Control-plane callbacks; record jobs check out the base commit only                                                                                                                                                           |
| Workflow `GITHUB_TOKEN`     | Each job, set per job (default none or read)                                                                                                                                                                                                                                                                  | Write only in: review jobs (`pull-requests`), `dependabot-auto-merge` (`contents`, `pull-requests`), `check-time` (`checks`), `context-budget-trim` (`issues`), `codeql` (`security-events`), system review (`pull-requests`) |
| Claude API key              | `MEDI_ANTHROPIC_APIKEY`; in the cloud, GCP Secret Manager (not set up yet)                                                                                                                                                                                                                                    | Summaries only, by the API, the digest and the video job; never logged; at most 40 requests a day, counted in Firestore across restarts and instances (R-MEDI-181, R-MEDI-181-2 in `claude-summarizer.md`)                    |
| Gemini and YouTube API keys | `MEDI_GEMINI_APIKEY`, `MEDI_YOUTUBE_APIKEY` for the `videoforecast` command; in prod, Secret Manager, read by `medi-video-forecast`; the Gemini key comes from the GitHub secret `GEMINI_API_KEY` through `medi-deploy`, the YouTube key is also in the Terraform state (ADR-0153)                            | Gemini requests (prepaid, at most 3 a day) and YouTube Data API reads (restricted to that API); never logged or put in a URL (R-MEDI-420-2 in `video-forecast-transcript.md`)                                                 |
| Phone notification key      | `MEDI_PUSH_PRIVATEKEY`; in prod, Secret Manager, read by `medi-api` and `medi-digest`; made once by a deploy, which can't read it back (ADR-0283)                                                                                                                                                             | Signs notifications to devices that signed up; never logged, returned, or in the Terraform state (R-MEDI-583-2 and R-MEDI-600 in `phone-notifications.md`)                                                                    |
| Web identity token          | The web server's memory; from the Cloud Run metadata server (ADR-0086)                                                                                                                                                                                                                                        | Proves the web service account to the private API in `X-Serverless-Authorization`; audience is `MEDI_API_AUDIENCE`; about an hour, cached until 5 minutes before expiry; never logged or sent to the browser (R-MEDI-200)     |
| Firebase ID token           | `medi_session` HttpOnly cookie on the web server's origin                                                                                                                                                                                                                                                     | Sign-in; at most an hour; checked by the API on every route (`sign-in.md`, `signed-in-api.md`)                                                                                                                                |
| Firebase refresh token      | `medi_refresh` HttpOnly cookie on the web server's origin, 30 days after last use                                                                                                                                                                                                                             | Gets a new Firebase ID token, by the web server's proxy only; never sent to the API or logged; the API still checks the invite on every call (ADR-0223, R-MEDI-581 in `google-sign-in.md`)                                    |
| Google OAuth client secret  | `MEDI_GOOGLE_CLIENTSECRET` on the web server (set by hand-written Terraform)                                                                                                                                                                                                                                  | Trades a sign-in code for Google's ID token at Google's token endpoint only; never logged or sent to the browser (R-MEDI-202 in `google-sign-in.md`)                                                                          |
| Terraform operator          | `medi-tf-apply` in GitHub Actions, after Andy approves the run; Andy's gcloud credentials and a Cloudflare zone token, on his machine                                                                                                                                                                         | The first applies `infra/prod` (ADR-0124), the second `infra/dns`; no agent holds either (`prod-infra.md`)                                                                                                                    |
| Cloud Run accounts          | `medi-web`, `medi-api`, `medi-digest`, `medi-video-forecast`, `medi-scheduler`, `medi-deploy` (GitHub Actions), `medi-tf-plan` (plans on PRs, read only), `medi-tf-check` and `medi-tf-apply` (Terraform on `main`; the second owns the project and waits for Andy's approval), `medi-spending-stop`; no keys | One account per process, each with only its own secrets (`prod-infra.md`)                                                                                                                                                     |
| Firestore access token      | The API (Cloud Run metadata server); the `invite` command (the runner's gcloud token)                                                                                                                                                                                                                         | Invite list with who reads CAIC's full Regional Discussion, saved areas, shared places, saved forecasts and daily counts; never stored (`invites.md`, `saved-areas.md`, `place-registry.md`, `open-meteo-answers.md`)         |

## Mitigations in place

- Project baseline: `main` ruleset, required checks, secret scanning + push protection, Dependabot, read-only default workflow token, actions pinned to SHAs.
- Jobs holding a write token or OIDC check out the base commit or the default branch, never PR code; no workflow uses `pull_request_target`.
- `CODEOWNERS` keeps `.github/`, `AGENTS.md` and `infra/` for Andy to merge.
- Dependabot: 7-day cooldown, at most 5 open PRs per ecosystem; Actions and major updates wait for Andy.
- Note (2026-12-21): platform action pins span three baseline commits (`1a42244`, `d80ab10`, `fc9c447`) while `.andy/baseline.json` records `b992ac9`. All are SHAs; a fix in a platform action reaches a caller only when its pin moves.
