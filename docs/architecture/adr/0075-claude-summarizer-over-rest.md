---
title: Claude summaries go through a Summarizer port, with a REST adapter on Claude Haiku 5.5
status: proposed
date: 2026-12-27
---

# ADR-0075: Claude summaries go through a Summarizer port, with a REST adapter on Claude Haiku 5.5

## Context

The brief promises AI summaries and caps Claude spend at about $5 a month, for about 10 users with several areas each. MEDI-181 adds the API's first call to Claude, with nothing user-facing yet. Risk R1 in the threat model says forecast text is untrusted and may try to steer the model, so the model must get no tools and its output is display text only.

The ticket offered Anthropic's Go SDK (`github.com/anthropics/anthropic-sdk-go/v2`) or plain REST, as ADR-0066 did for Firestore. The build procedure forbids adding dependencies in an unattended build. The API also needs one call, with one text answer, which is about 150 lines over `net/http`.

## Decision

- **A port in the domain.** `internal/summary` owns `Summarizer` (`Summarize(ctx, Request) (Result, error)`), `Request` (Medi's own `System` text and the untrusted `Prompt`), `Result` (text, input tokens, output tokens) and three errors: `ErrNotConfigured`, `ErrNoSummary` and `ErrUnavailable`. `internal/summary/summarytest` has a fake for domain tests.
- **A REST adapter.** `internal/providers/anthropic` sends `POST https://api.anthropic.com/v1/messages` with `x-api-key` and `anthropic-version: 2023-06-01`. The body has `model`, `max_tokens`, `system` and one user message, and no `tools` or `tool_choice` field, so the model can call no tools.
- **Model.** `MEDI_ANTHROPIC_MODEL`, default `claude-haiku-5-5`, the cheapest current model. The ticket sized it at about 20 areas a day within $5 a month. A blank value is refused at startup.
- **Caps.** `max_tokens` defaults to 1,024 per request. Each try times out after 30 seconds. The adapter retries once, after 2 seconds, on a network error, a timeout, a 429 or a 5xx (including 529, overloaded); never on a 4xx or a cancelled request. Answers are capped at 1 MB.
- **What counts as a summary.** Only a `stop_reason` of `end_turn` or `stop_sequence` with some text. A `refusal`, a `max_tokens` cut-off, or any other stop is `ErrNoSummary`. The token counts still come back, because they were spent.
- **No key, no request.** `MEDI_ANTHROPIC_APIKEY` unset or blank means `ErrNotConfigured` and no request. The key is sent only in a header, never logged; an error answer is logged by status only.

## Consequences

- Nothing calls the summarizer yet. The ticket that builds summaries wires it in `cmd/api/app.go`, writes the prompt, and adds the monthly spend cap. The per-request `max_tokens` cap alone does not bound the monthly bill.
- A deploy needs the key in GCP Secret Manager, passed to Cloud Run as `MEDI_ANTHROPIC_APIKEY`. That is not set up yet.
- If later work needs streaming, prompt caching or tools, the SDK may be worth adding; that is an adapter change behind the same port.
- The integration test (`-tags integration`) makes one real request and skips without a key.
