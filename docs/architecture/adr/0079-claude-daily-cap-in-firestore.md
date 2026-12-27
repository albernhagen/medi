---
title: The Claude daily request cap is counted in Firestore, one document per UTC day
status: proposed
date: 2026-12-27
---

# ADR-0079: The Claude daily request cap is counted in Firestore, one document per UTC day

## Context

The brief caps Claude spend at about $5 a month. ADR-0075 capped the Claude adapter at 40 requests per UTC day, but counted them in memory: a restart, a deploy or a second Cloud Run instance starts at zero, so it is not a hard cap (risk R-MEDI-181). MEDI-183 asks for a cap that holds across restarts and instances, and a log line that shows what each request cost.

The API already keeps the invite list and saved areas in Firestore and has a REST client with transactions (`internal/firestorerest`, ADR-0066, ADR-0067, ADR-0069). Cloud Run scales to more than one instance, so a count in one process can't be shared.

## Decision

- **A port in the domain.** `internal/summary` owns `CallCounter`: `Take(ctx, day, limit) (count, error)` records one call on a UTC day (`2006-01-02`) unless `limit` are recorded, and returns the day's count. At the limit it records nothing and returns `ErrLimitReached`; any other error means the count is unknown. `summarytest.Counter` is the in-memory fake.
- **A Firestore adapter.** `internal/summary/firestorecalls` keeps each UTC day as the document `claudeCalls/{YYYY-MM-DD}`, integer field `count`. `Take` reads the document (POST `batchGet`, ADR-0069) and writes `count + 1` in one transaction. Two requests at once both read the document, so Firestore refuses one commit (409 ABORTED) and `RunInTransaction` tries it again, at most 5 times; the retry sees the new count. A missing document is 0. A new day is a new document, so the count starts again at midnight UTC with no reset job. Old documents stay; each is a few bytes, about 365 a year.
- **The adapter counts every try.** `anthropic.Client` calls `Take` before each try, the retry included. Past the cap it sends nothing and returns `summary.ErrLimitReached` ("daily limit reached"). If Firestore can't be read or written it sends nothing and returns `summary.ErrUnavailable`: it fails closed. Without a counter, the client reports not configured.
- **The setting.** `MEDI_ANTHROPIC_DAILYCAP`, default 40, from 1 to 40; startup refuses anything else. At ADR-0075's figures (about 20,000 input and 1,024 output tokens each on `claude-haiku-5-5`), 40 a day is about $3 a month. `anthropic.NewClient` also holds any higher value to 40. Raising the ceiling is a code change, on purpose.
- **A cost log line.** Each request Claude answers logs `msg="Claude call"` at info with `model`, `input_tokens`, `output_tokens`, `stop_reason`, `calls_today` and `daily_cap`. Never the prompt, the answer or the key.
- **The in-memory count is removed** (`internal/providers/anthropic/budget.go`). The 64 KB prompt cap stays.

## Consequences

- Each Claude request costs one Firestore transaction first (a begin, a read and a commit): 1 read and 1 write, at most 40 a day, well inside Firestore's free tier.
- A request that Firestore counted but that then failed before reaching Claude still counts. The error is on the safe side.
- Under heavy contention a request can get `firestorerest.ErrAborted` after 5 tries and send nothing.
- The browser can't read or write `claudeCalls`: `firestore.rules` already denies every client every path.
- `cmd/summarize`, which a person runs by hand, uses a count of its own that allows one request and its retry per run. It needs no Firestore access, and its requests are not in the shared count.
- `cmd/api/app.go` doesn't build the summarizer yet, because no route calls it: `MEDI_ANTHROPIC_DAILYCAP` is checked at startup but caps nothing until then. MEDI-185, the summary endpoint, has this wiring and a test that the configured cap reaches the client in its criteria. It builds `firestorecalls.New` over the same Firestore client as saved areas and passes it as `anthropic.Options.Counter`, with `cfg.Anthropic.DailyCap`.
- Supersedes ADR-0075's in-memory daily count; the rest of ADR-0075 stands.
