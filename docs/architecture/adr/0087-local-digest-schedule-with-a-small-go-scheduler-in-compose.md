---
title: A small Go scheduler in compose runs the digest on a daily window, configured by environment
status: proposed
date: 2026-12-27
---

# ADR-0087: A small Go scheduler in compose runs the digest on a daily window, configured by environment

## Context

The digest command (ADR-0081) runs by hand. MEDI-171 wants it to run every 15 minutes from 05:30 to 07:30 America/Denver without anyone starting it, so a later ticket can decide on each run whether to send. All three values must be changeable without a code change. The API image is distroless: no shell, no cron.

## Decision

- **A new compose service, `digest-cron`.** It uses the API image, with `cmd/digestcron` as its entrypoint and the digest command as its arguments.
- **`cmd/digestcron` is a small loop.** `internal/digestschedule` is a pure function from a start, an end, an interval and a time zone to the next run time. The command sleeps until then, runs the command and logs the start and the end (status, duration). A failed run is logged and the schedule goes on. Runs never overlap, and one run has a 116-minute cap.
- **Config is environment variables:** `MEDI_DIGEST_SCHEDULE_START`, `_END`, `_INTERVAL`, `_TIMEZONE`, with the defaults above in `compose.yaml`. A bad value stops the service at start.
- **Rejected: a cron image (Alpine crond, supercronic).** It adds a third-party image to pin and a shell to the stack, and cron expressions can't say "every 15 minutes between two times" in one readable setting.
- **Rejected: running the digest in a loop inside `cmd/digest`.** It mixes the job with its timing and makes the one-shot command harder to run by hand.

## Consequences

- `docker compose up` now also runs the digest in the window each day. It only reaches Mailpit and the emulators, as before.
- The API image carries two more small binaries. The API's own entrypoint is unchanged.
- Cloud scheduling (Cloud Scheduler) is still a later decision.
