# Security: Claude summarizer

Covers the outbound call to Claude's Messages API and its key (MEDI-181, [ADR-0075](../architecture/adr/0075-claude-summarizer-over-rest.md)): `apps/api/internal/summary` (the port) and `apps/api/internal/providers/anthropic` (the adapter). No route calls it yet.

## Entry points

| Entry point                                   | Who can reach it     | Authn/authz               | Note                                                                                |
| --------------------------------------------- | -------------------- | ------------------------- | ----------------------------------------------------------------------------------- |
| Outbound `POST api.anthropic.com/v1/messages` | Only the API process | HTTPS; `x-api-key` header | No tools; `max_tokens` 1,024; 30-second timeout; at most one retry; 1 MB answer cap |

## Credentials and settings

`MEDI_ANTHROPIC_APIKEY` is a secret. In the cloud it belongs in GCP Secret Manager, passed to Cloud Run as an environment variable; never in the repo, `config.yaml` or logs. Unset, the adapter makes no request. The adapter sends it only as a header; errors name the URL and status, never the key or the answer body. `MEDI_ANTHROPIC_MODEL` is not secret.

## What is untrusted

- The `Prompt` text: forecast and discussion text from providers, which may try to steer the model (R1).
- Claude's answer: shown as text only, never as HTML and never acted on.

## Mitigations in place

- The request has no `tools` field, so the model cannot call anything; a test checks it.
- A refusal, a `max_tokens` cut-off or any other stop reason but `end_turn` and `stop_sequence` gives no summary.
- One retry at most, only on a network error, a timeout, a 429 or a 5xx, so a failure costs at most two requests.

## Open risks

| ID           | Risk                                                                                                  | Likelihood          | Status | Owner | Next step                                                                                                         |
| ------------ | ----------------------------------------------------------------------------------------------------- | ------------------- | ------ | ----- | ----------------------------------------------------------------------------------------------------------------- |
| R-MEDI-181   | Nothing caps monthly Claude spend yet: `max_tokens` caps each request, not how many requests are made | low (no caller yet) | open   | Andy  | The ticket that calls the summarizer adds a daily request or token cap that fits $5 a month, and caches summaries |
| R-MEDI-181-2 | A leaked `MEDI_ANTHROPIC_APIKEY` lets anyone spend on the account                                     | low                 | open   | Andy  | Keep it in Secret Manager; set a spend limit on the Anthropic account; rotate on any leak                         |
