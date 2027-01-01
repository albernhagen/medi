---
title: A Claude summary may use 3,072 output tokens, and a refusal is logged with its reason
status: proposed; the output limit amended by ADR-0971 for the video summaries (5,120 tokens)
date: 2026-12-29
---

# ADR-0108: A Claude summary may use 3,072 output tokens, and a refusal is logged with its reason

Supersedes two rules of [ADR-0075](0075-claude-summarizer-over-rest.md): `max_tokens` of 1,024, and logging an error answer by status only.

## Context

On the first deploy the live site showed no AI summary for Red Mountain Pass. That day one avalanche problem covered six aspects in two bands. The prompt asks for an avoid item for each, so the answer alone is near 1,000 tokens, and Claude's thinking counts against the same limit. An answer cut off at the limit is thrown away whole. This is the likely cause; the logs had not been read when this was written.

The log also gave a bare status for a refused request, so an account with no credit and a malformed request looked the same.

## Decision

- **`max_tokens` is 3,072.** At about 20,000 input tokens and a full 3,072 output tokens, 40 requests a day cost at most about $4.30 a month on `claude-haiku-5-5`, still under the brief's $5. A normal answer uses far less, and only used tokens are billed.
- **Shorter reasons.** The prompt asks for at most 12 words in each.
- **A refusal logs a reason.** It is Anthropic's documented error type, plus "the Claude account has no credit left" when the message says so. Every word comes from the code; the answer's own text is never logged.

## Consequences

- A summary can take longer. Each try still ends after 30 seconds.
- The $5 account limit stays the backstop. A dearer model needs a lower daily cap, as before.
