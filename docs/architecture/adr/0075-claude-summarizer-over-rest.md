---
title: Claude summaries go through a Summarizer port, with a REST adapter on Claude Haiku 5.5
status: proposed; its in-memory daily count superseded by ADR-0079; its 1,024-token output limit and status-only error log superseded by ADR-0108
date: 2026-12-27
---

# ADR-0075: Claude summaries go through a Summarizer port, with a REST adapter on Claude Haiku 5.5

## Context

The brief promises AI summaries and caps Claude spend at about $5 a month, for about 10 users with several areas each. MEDI-181 adds the API's first call to Claude, with nothing user-facing yet. Risk R1 in the threat model says forecast text is untrusted and may try to steer the model, so the model must get no tools and its output is display text only.

The ticket offered Anthropic's Go SDK (`github.com/anthropics/anthropic-sdk-go/v2`) or plain REST, as ADR-0066 did for Firestore. The build procedure forbids adding dependencies in an unattended build. The API also needs one call, with one text answer, which is about 150 lines over `net/http`.

## Decision

- **A port in the domain.** `internal/summary` owns `Summarizer` (`Summarize(ctx, Request) (Result, error)`), `Request` (Medi's own `System` text and the untrusted `Prompt`), `Result` (text, input tokens, output tokens) and four errors: `ErrNotConfigured`, `ErrNoSummary`, `ErrUnavailable` and `ErrLimitReached`. `internal/summary/summarytest` has a fake for domain tests.
- **A REST adapter.** `internal/providers/anthropic` sends `POST https://api.anthropic.com/v1/messages` with `x-api-key` and `anthropic-version: 2023-06-01`. The body has `model`, `max_tokens`, `system` and one user message, and no `tools` or `tool_choice` field, so the model can call no tools.
- **Model.** `MEDI_ANTHROPIC_MODEL`, default `claude-haiku-5-5`, the cheapest current model. The ticket sized it at about 20 areas a day within $5 a month. A blank value is refused at startup.
- **Caps.** `max_tokens` defaults to 1,024 per request. Each try times out after 30 seconds. The adapter retries once, after 2 seconds, on a network error, a timeout, a 429 or a 5xx (including 529, overloaded); never on a 4xx or a cancelled request. Answers are capped at 1 MB.
- **Spend caps.** At most 40 requests per UTC day (`DefaultDailyRequests`), retries included, and at most 64 KB of `System` plus `Prompt` per request. Past either, the adapter sends nothing and returns `ErrLimitReached`. The input builder can fill most of 64 KB on a stormy day (discussion, problems and alerts), and a smaller cap would drop the summary just then. At about 20,000 input and 1,024 output tokens each, 40 requests a day cost about $3 a month on `claude-haiku-5-5` ($0.10 and $0.50 per million tokens). A dearer model costs more at the same cap: `claude-sonnet-5-6` ($2 and $10) would be about $60, so lower the cap with the model.
- **Little thinking.** `claude-haiku-5-5` thinks by default, and thinking counts against `max_tokens`. The request sets `output_config.effort` to `low`, so it rarely uses up the 1,024 tokens before the summary is done.
- **What counts as a summary.** Only a `stop_reason` of `end_turn` or `stop_sequence` with some text. A `refusal`, a `max_tokens` cut-off, or any other stop is `ErrNoSummary`. The token counts still come back, because they were spent.
- **No key, no request.** `MEDI_ANTHROPIC_APIKEY` unset or blank means `ErrNotConfigured` and no request. The key is sent only in a header, never logged; an error answer is logged by status only.

## Consequences

- Nothing calls the summarizer yet. The ticket that builds summaries wires it in `cmd/api/app.go` and writes the prompt.
- The daily count is in memory, like Open-Meteo's (ADR-0048). A restart starts it at zero and each instance has its own, so it does not bound the bill for certain. MEDI-183 adds a cap that survives restarts, before a deployed API gets a key.
- A deploy needs the key in GCP Secret Manager, passed to Cloud Run as `MEDI_ANTHROPIC_APIKEY`. That is not set up yet.
- If later work needs streaming, prompt caching or tools, the SDK may be worth adding; that is an adapter change behind the same port.
- The integration test (`-tags integration`) makes one real request and skips without a key.
