---
title: Ask for video summaries as structured JSON with more room, and keep trying refused counties
status: proposed; "late retries stop at 5 of the 15 requests" and the monthly cost amended by ADR-0982 (one pass over the saved areas is kept, of 24 requests)
date: 2027-01-01
---

# ADR-0971: Ask for video summaries as structured JSON with more room, and keep trying refused counties

Amends [ADR-0298](0298-recover-from-a-refused-video-takeaway.md) (a county gets two tries for a video) and [ADR-0108](0108-more-room-for-the-claude-answer.md) (every Claude answer may use 3,072 output tokens). The checks of each field don't change. Ticket MEDI-980.

## Context

On 2027-01-01 four of eight saved areas had no summary of Chris Tomer's Dec 31 video, Red Mountain Pass among them, though the job had finished its runs and the video covers them. The missing counties stood between written ones in the job's order, so a limit or an outage doesn't explain it. The likely cause is an answer that couldn't be read: cut off at the output limit, which also counts thinking, or with a quotation mark from his words that wasn't escaped. The production logs had not been read when this was written. After two such answers a county was never asked about again for that video.

## Decision

- **The request holds a JSON schema.** `summary.Request` has a new field, `Schema`, which the Claude adapter sends as `output_config.format` ([structured outputs](https://platform.claude.com/docs/en/build-with-claude/structured-outputs)). No live request had shown that the model accepts it when this was written; `TestSummarizeWithASchema_Integration` sends one, with a key. Only the video summary sets it. Word limits and the limit of four storms can't be in a schema, so Medi's own checks keep them.
- **A video summary may use 5,120 output tokens** (`Request.MaxTokens`). With every field at its word limit an answer is about 1,000. At 40 requests a day with about 20,000 input tokens each, and every answer at its limit, a 30-day month costs about $4.70 on `claude-haiku-5-5`, where it was $4.30. The brief allows $5. A try may take 50 seconds instead of 30, so the API gives the video summary route 110 seconds, for a try and its retry.
- **A cut-off answer keeps its complete fields.** The adapter returns it in `Result.Partial`, still with `ErrNoSummary`, so no other caller can show it by mistake. Each complete field goes through the same checks. A list of storms that wasn't finished is left out.
- **The job asks again about a county refused twice,** at least 3 hours after the last try, until there is a newer video. Counties never refused go first, then the longest waiting.
- **Retries leave room for the next video.** On a UTC day after the video's own, they stop once 5 of the day's 15 requests are used. Without this, four counties that keep failing could use up the 15 in the early runs, before his next video comes out at about 10 AM in Denver.

## Options not taken

- Ask for his words in single quotation marks: needed only if the model didn't support a schema.
- Repair broken JSON: a guess at where a quotation ends can change what he is said to have said.
- Retry from an opened page too: page views would then spend the requests kept for the next video.
- Remember each county's place, so a retry needs no lookup: one more thing stored, to save a few lookups a day.

## Consequences

- `MEDI_ANTHROPIC_MODEL` must name a model that supports structured outputs. With another one every video summary request would be refused, and the job would say so and exit 1.
- While a refused county waits for a request, or belongs to an area that was deleted, each hourly run looks up the saved points again: at most 60 requests to Nominatim a run, as ADR-0298 accepts for a point without a state.
- An hourly run with nothing to do makes one more Firestore query, for the video's summaries.
- The schema can't stop Claude from ending a field at a quotation mark it meant to escape. Before, that lost the whole answer; now the field shows without its end, which could hold a doubt. The prompt still asks Claude to escape quotation marks, and the video is linked beside the text.
