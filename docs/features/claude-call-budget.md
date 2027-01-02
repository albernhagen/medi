# Claude daily call cap and cost log

Medi sends at most `MEDI_ANTHROPIC_DAILYCAP` requests to Claude per UTC day (default 40), across every API instance and restart. That keeps Claude spend at most at about $4.98 for a 30-day month ($5.15 for a 31-day one) on `claude-haiku-5-5`, where the brief allows about $5 (the sum is in [ADR-0982](../architecture/adr/0982-keep-claude-requests-for-the-new-video.md); output limits: 3,072 tokens in [ADR-0108](../architecture/adr/0108-more-room-for-the-claude-answer.md), and 5,120 for the video summaries in [ADR-0971](../architecture/adr/0971-video-summaries-as-structured-output-and-retries.md)). Decision: [ADR-0079](../architecture/adr/0079-claude-daily-cap-in-firestore.md), which replaces the in-memory count of [ADR-0075](../architecture/adr/0075-claude-summarizer-over-rest.md).

## Product

- Once the day's requests reach the cap, no summary is written until midnight UTC. The summarizer returns `summary.ErrLimitReached`, whose message says "daily limit reached", so the page can show a plain message instead of a summary. No route calls the summarizer yet; the endpoint ticket (MEDI-185) connects the count and this setting, and the page shows that message.
- `cmd/summarize`, run by hand, has its own count: one request and its retry per run, not in the day's count.
- Summaries of Chris Tomer's video use at most 24 of the day's requests ([ADR-0982](../architecture/adr/0982-keep-claude-requests-for-the-new-video.md)), which leaves at least 16 for area summaries. Work for an earlier day's video and opened Tomer tabs leave enough of the 24 for the new video ([how](tomer-video-summary.md#how-the-days-requests-are-shared)).
- Summaries the daily email makes before it is sent use at most 20 ([ADR-0313](../architecture/adr/0313-digest-makes-missing-summaries.md), [daily digest](daily-digest.md#summaries)). The two shares add up to more than 40, so on a day when the video uses all of its 24, the email and page views share 16.
- Until Chris Tomer's new video has had its first pass, or 15:00 in Denver, the email and page views stop at 40 less the requests kept for it ([how](tomer-video-summary.md#how-the-days-requests-are-shared)). The log then says the daily limit is reached with `calls_today` under `daily_cap`.
- A retry after a failed request counts as a request.
- A restart, a deploy or a second Cloud Run instance does not reset the count.
- If the count can't be read or written in Firestore, Medi sends nothing and the summarizer returns `summary.ErrUnavailable`.
- Without a count store (or an API key), the summarizer reports not configured and sends nothing.
- A prompt over 64 KB is still refused before any count, as before.

## Settings

| Variable                  | Default | Meaning                                                                                             |
| ------------------------- | ------- | --------------------------------------------------------------------------------------------------- |
| `MEDI_ANTHROPIC_DAILYCAP` | `40`    | Claude requests allowed per UTC day, retries included; from 1 to 40 (startup refuses anything else) |

## The log line

Each request Claude answers with HTTP 200 logs one line at info level:

```
level=INFO msg="Claude call" component=anthropic-client model=claude-haiku-5-5 input_tokens=18250 output_tokens=412 stop_reason=end_turn calls_today=7 daily_cap=40
```

| Field           | Meaning                                                                    |
| --------------- | -------------------------------------------------------------------------- |
| `model`         | The model the request named (`MEDI_ANTHROPIC_MODEL`)                       |
| `input_tokens`  | Input tokens Claude billed for the request                                 |
| `output_tokens` | Output tokens Claude billed, thinking included                             |
| `stop_reason`   | Why the answer ended; only `end_turn` and `stop_sequence` give a whole one |
| `calls_today`   | The day's count, this request included, across every instance              |
| `daily_cap`     | `MEDI_ANTHROPIC_DAILYCAP`                                                  |

Cost per request is `input_tokens` times the model's input price plus `output_tokens` times its output price; for `claude-haiku-5-5`, $0.10 and $0.50 per million tokens. The line never holds the prompt, the answer or the key.

Other lines:

- `msg="Claude answered with an error"` (warn): `status`, `reason`, `model`, `calls_today`. `reason` is Anthropic's error type in fixed words, and says when the account has no credit left. Claude billed no tokens.
- `msg="Claude request not made: daily limit reached"` (warn): `calls_today`, `daily_cap`. When a feature's own share is used up, `calls_today` is that share's count (up to 24 for the video, or fewer when work must leave some for the new video; 20 for the email).
- `msg="Claude's answer was cut off at its output limit"` (warn): `max_tokens`, `model`. It holds nothing of the answer.
- `msg="Claude request not made: the daily call count could not be read"` (error): the Firestore error, without its URL.

## How it works

- `apps/api/internal/summary/summary.go`: the `CallCounter` port. `Take(ctx, day, limit)` records one call on a UTC day unless `limit` are recorded, and returns the day's count.
- `CallShare`, in the same file: the counter for a feature with a daily share of its own. It counts each request in the feature's count and then in the shared one. The video uses the collection `videoSummaryCalls`, the daily email `digestSummaryCalls`.
- `apps/api/internal/summary/firestorecalls`: the Firestore adapter. Each UTC day is the document `claudeCalls/{YYYY-MM-DD}` with an integer field `count`. `Take` reads it and writes the new count in one transaction through `internal/firestorerest`, so two requests at once can't both take the last call: Firestore refuses one commit and its retry sees the new count. A new day is a new document, so the count starts at zero at midnight UTC. Old documents stay; each is a few bytes.
- `apps/api/internal/providers/anthropic/client.go`: `Options.Counter` and `Options.DailyCap`. Each try, the first and the retry, calls `Take` before it sends anything. `Options.NoRetry`, which the daily email sets, leaves the second try out.
- `apps/api/internal/summary/summarytest`: `Counter`, an in-memory fake with the same rules, for tests.
- Tests: `client_test.go` (the cap until midnight UTC, the retry counted, the default cap, no request when the count can't be read, the log line), `firestorecalls_test.go` (counting, the new day, many calls at once, Firestore failures, bad documents) and `firestorecalls_integration_test.go` (calls at once at the cap and the new day, against the Firestore emulator: `FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/summary/firestorecalls/` with `docker compose up -d firebase-emulators`).
