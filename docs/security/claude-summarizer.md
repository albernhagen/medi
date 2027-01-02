# Security: Claude summarizer

Covers the outbound call to Claude's Messages API and its key (MEDI-181, [ADR-0075](../architecture/adr/0075-claude-summarizer-over-rest.md)), and the daily cap counted in Firestore (MEDI-183, [ADR-0079](../architecture/adr/0079-claude-daily-cap-in-firestore.md)): `apps/api/internal/summary` (the ports), `apps/api/internal/providers/anthropic` (the Claude adapter) and `apps/api/internal/summary/firestorecalls` (the count). `GET /areas/{id}/summary`, the video summaries and the digest job call it.

## Entry points

| Entry point                                   | Who can reach it                                                   | Authn/authz                                                      | Note                                                                                                                                                                                                           |
| --------------------------------------------- | ------------------------------------------------------------------ | ---------------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Outbound `POST api.anthropic.com/v1/messages` | The API process, the video job and, since MEDI-782, the digest job | HTTPS; `x-api-key` header                                        | No tools; `max_tokens` 3,072 and a 30-second timeout, or 5,120 and 50 seconds for a video summary; at most one retry; 1 MB answer cap; 64 KB prompt cap; at most 40 requests per UTC day, counted in Firestore |
| Firestore document `claudeCalls/{YYYY-MM-DD}` | The API process, the video job and the digest job                  | Cloud Run's service account; `firestore.rules` deny every client | Read and written in one transaction before each request; a browser can't read or change it                                                                                                                     |

## Credentials and settings

`MEDI_ANTHROPIC_APIKEY` is a secret. In the cloud it belongs in GCP Secret Manager, passed to Cloud Run as an environment variable; never in the repo, `config.yaml` or logs. Unset, the adapter makes no request. The adapter sends it only as a header; errors name the URL and status, and the log adds a reason in fixed words, never the key or the answer body. `MEDI_ANTHROPIC_MODEL` and `MEDI_ANTHROPIC_DAILYCAP` (1 to 40, default 40; startup refuses anything else) are not secret.

## What is untrusted

- The `Prompt` text: forecast and discussion text from providers, which may try to steer the model (R1).
- Claude's answer: shown as text only, never as HTML and never acted on.

## Mitigations in place

- The request has no `tools` field, so the model cannot call anything; a test checks it.
- A refusal, a `max_tokens` cut-off or any other stop reason but `end_turn` and `stop_sequence` gives no summary. What was written before a cut-off comes back apart from a finished answer (`Result.Partial`). Only the video summary reads it: it keeps the fields written to their end, after the same checks ([ADR-0971](../architecture/adr/0971-video-summaries-as-structured-output-and-retries.md)).
- A JSON schema sent with a request is fixed text in the code. It sets the answer's shape only, so every check of the answer stays.
- One retry at most, only on a network error, a timeout, a 429 or a 5xx, so a failure costs at most two requests.
- At most `MEDI_ANTHROPIC_DAILYCAP` (40) requests per UTC day, retries included, and 64 KB of prompt each: at most about $4.98 for a 30-day month and $5.15 for a 31-day one on the default model ([ADR-0982](../architecture/adr/0982-keep-claude-requests-for-the-new-video.md)). The Anthropic account's $5 spend limit stops anything past $5. Area summaries, on the page and in the email, stop short of the 40 by what Chris Tomer's new video still needs. Past either cap nothing is sent. The day's count is the Firestore document `claudeCalls/{YYYY-MM-DD}`, read and written in one transaction before each try, so a restart or a second instance doesn't reset it. If Firestore can't be read, nothing is sent. Without a counter the client reports not configured. Tests cover the cap, the new count at midnight UTC, the retry, a failed read and calls at once (with a fake Firestore, and against the emulator under `-tags integration`).
- The digest job sends at most 20 of the 40 and never retries ([ADR-0313](../architecture/adr/0313-digest-makes-missing-summaries.md)). Its own count is `digestSummaryCalls/{YYYY-MM-DD}`, taken before the shared one. A used-up or unreadable count means no request.
- Each answered request logs the model, input and output tokens and the day's count, so spend can be checked from the logs. The line never holds the prompt, the answer or the key.

## Open risks

| ID           | Risk                                                                                                                                                                                                                                                                                                                                      | Likelihood | Status    | Owner | Next step                                                                                                                     |
| ------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------- | --------- | ----- | ----------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-181   | The daily request cap could be bypassed, so monthly spend passes $5. Mitigated by MEDI-183: the count is in Firestore, shared by every instance and kept across restarts; Firestore failing means no request. Left: anyone with write access to the Firestore database (the API's service account, a project owner) could lower the count | low        | mitigated | Andy  | Keep Firestore write access to the API's service account and owners; set a spend limit on the Anthropic account as a backstop |
| R-MEDI-181-2 | A leaked `MEDI_ANTHROPIC_APIKEY` lets anyone spend on the account                                                                                                                                                                                                                                                                         | low        | open      | Andy  | Keep it in Secret Manager; set a spend limit on the Anthropic account; rotate on any leak                                     |
