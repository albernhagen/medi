# AI summaries

How Medi writes, checks, stores and serves the summary of an area's conditions.

## Input

The `internal/summary` domain package gathers what the AI summary will read for one point into a bounded bundle: each model's snow, gusts and wind for today plus 2 days, the avalanche forecast, observations and the NWS discussion and warnings, or Environment Canada's town forecast and alerts for a Canadian point. It also holds the point's [mountain region](../../features/mountain-regions.md), such as the San Juans, so Claude can tell which parts of a forecast text are for it.

It reads the weather and avalanche services through its own ports, marks free text untrusted and cut, never includes CAIC's Regional Discussion, and gives each bundle a share key (forecast point and avalanche zone) and a content hash ([ADR-0074](../adr/0074-summary-input-bundle.md), [feature](../../features/summary-input-bundle.md)).

The county behind the region comes through the `LocationSource` port, which the location service answers from its cached OpenStreetMap lookup of the rounded point. When the lookup fails, the bundle is built without a region ([ADR-0332](../adr/0332-mountain-region-in-the-summary-input.md)).

The bundle also holds the last 7 days: danger by elevation band, listed problems, and the snow station's new snow, depth, low and high. They come through the `HistorySource` port, which `SummaryDays` in `internal/history` answers from the service behind `GET /history`, for the API and the digest job. Code works out how many days in a row each current problem has been listed, and says when there are too few days for a trend ([ADR-0308](../adr/0308-history-in-the-summary-input.md)).

## Writing and checking

The package's `Writer` puts a bundle inside a data fence in the prompt, asks the `Summarizer` once, and checks the answer in code: exact JSON shape, fixed aspect and band lists, no links or markup, and ride or avoid items only while the avalanche forecast is current and only where the ratings and problems allow. The `apps/api/cmd/summarize` command runs it by hand for one point ([feature](../../features/ai-summary.md), [security](../../security/ai-summary.md)).

## Storing and serving

The package's `Service` stores one summary per share key behind its `Store` port, as the Firestore document `summaries/{shareKey}` through `internal/summary/firestoresummaries`: it calls the `Writer` only when nothing usable is stored, or the hash changed and the stored summary is at least 3 hours old, one call per key at a time per instance, and never serves a summary whose avalanche forecast expired or was replaced. Its callers are the API's `GET /areas/{id}/summary` and the digest job, which asks right before it sends an email ([ADR-0313](../adr/0313-digest-makes-missing-summaries.md)) ([ADR-0084](../adr/0084-shared-summaries-by-share-key.md), [feature](../../features/shared-summaries.md)).

`GET /areas/{id}/summary` serves the area's AI summary in a call of its own, since Claude can take seconds; `/forecast` streams it in under a saved area's summary sentence and never asks for any other point ([feature](../../features/ai-summary.md)).

Each new summary is also copied to `summaryDays/{shareKey}_{date}`, with the date in the area's time zone and the avoid list as it was shown, so a past day can be opened later. Copies never expire. With it goes `summaryPoints/{point}_{date}`, from which `GET /history` tells which days have one ([ADR-0290](../adr/0290-area-history-route.md)). A copy that can't be written is logged and costs no other call. No page reads them yet ([ADR-0254](../adr/0254-dated-summaries.md)).

## Calls to Claude

AI summaries go through the `Summarizer` port in `internal/summary`; its adapter, `internal/providers/anthropic`, calls Claude's Messages API over REST with no tools, a `max_tokens` cap, a 30-second timeout, at most one retry and at most `MEDI_ANTHROPIC_DAILYCAP` (40) requests a day, retries included.

The adapter uses the model `MEDI_ANTHROPIC_MODEL` (default `claude-haiku-5-5`). Without `MEDI_ANTHROPIC_APIKEY` it reports not configured. The API builds it with the shared Firestore count for `GET /areas/{id}/summary`; the digest job with the same count and one of its own, at most 20 requests a day, and no retry; `cmd/summarize` has a count of its own that allows 2 requests a run ([ADR-0075](../adr/0075-claude-summarizer-over-rest.md)).

The day's count is the Firestore document `claudeCalls/{YYYY-MM-DD}`, behind the `CallCounter` port in `internal/summary` and read and written in one transaction by `internal/summary/firestorecalls`, so restarts and instances share it; when Firestore can't be read no request is sent, and each answered request logs its model, tokens and the day's count ([ADR-0079](../adr/0079-claude-daily-cap-in-firestore.md), [feature](../../features/claude-call-budget.md)).

## Changed by ADR-0117

[ADR-0117](../adr/0117-avoid-list-in-code-and-fewer-summary-calls.md) changes two of the AI summary rules above. The avoid list no longer comes from Claude: code builds it from the center's ratings and problems, one line each, every time a summary is served. A stored summary whose inputs changed is remade after 6 hours, not 3, or sooner when a new day starts in the area's time zone, and a failed call is not repeated for the same share key for 15 minutes.
