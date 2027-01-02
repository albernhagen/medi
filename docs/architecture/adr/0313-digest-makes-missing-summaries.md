---
title: The digest makes a missing AI summary before it sends
status: proposed; "at most 20 of the day's 40" amended by ADR-0982 (fewer while Chris Tomer's new video still needs requests)
date: 2026-12-31
---

# ADR-0313: The digest makes a missing AI summary before it sends

Replaces one rule of [ADR-0094](0094-digest-html-with-forecasts-and-stored-summaries.md): that the daily email (the digest) only reads stored summaries and never calls Claude. The rest of that ADR stands.

## Context

The API makes an area's summary when someone opens its page. Every summary ends when a new avalanche forecast comes out or a new day starts. The email goes out from 05:30, before most people open Medi, so its summary was often missing or from the evening before (MEDI-782).

## Decision

- **The digest asks the shared summary service** ([ADR-0084](0084-shared-summaries-by-share-key.md), [ADR-0117](0117-avoid-list-in-code-and-fewer-summary-calls.md)) for each area, as the API does for a page view. A usable stored summary is reused. A new one is stored, so the page shows it too.
- **It asks last.** The digest's `Conditions` port gets a method of its own, `Summary`. The run calls it after it has claimed the person's email and read every forecast, so a person who waits costs nothing.
- **One request a run for each share key** (the name that areas with the same forecast point and avalanche zone share). The run remembers the outcome, also a failure, and its Claude client does not retry.
- **At most 20 of the day's 40 Claude requests**, counted in `digestSummaryCalls/{YYYY-MM-DD}` and in the shared `claudeCalls` ([ADR-0079](0079-claude-daily-cap-in-firestore.md)). The monthly limit of about $4.30 does not change.
- **At most 4 minutes a run**, and never the run's last minute. The run stops itself after 9 minutes.
- **A summary never stops an email.** On any failure the email goes as before: the stored summary if it is still current and under 24 hours old, or none.
- **The input is the same as the API's**, the last 7 days included ([ADR-0308](0308-history-in-the-summary-input.md)). Without them, most mornings' stored summary would say nothing about change over time. The code that joins the past days to the summary moves from `cmd/api` to `internal/history`, so both use it.
- **One type for a share of the daily cap,** `summary.CallShare`, serves the digest and the video summaries ([ADR-0189](0189-video-summaries-per-county.md)), which had their own copy.

## Consequences

- Most mornings the first email makes the summaries, and the pages reuse them for up to 6 hours. Then the usual rules apply.
- Emails go out later by the time Claude takes, up to 4 minutes on a bad day.
- With the video's 15, a day can leave 5 requests for page views. That needs 20 areas with different points in the emails and 15 video requests.
- With over 20 distinct areas, the later ones get no new summary that day. Quiet areas count too, though the email shows no summary for them.
- The digest now reads snow stations and stored past days for each point, under the same caps as the API, each run with counts of its own.
- A page view and the digest can ask for the same summary at the same moment and spend two requests. The last one is kept.

## Options not taken

- **A separate job before the email:** it would have to repeat the wait for the avalanche forecast, and would make summaries for people whose email never goes.
- **Let the digest call the API:** a new way in, with a service sign-in, for code the digest can run itself.
- **Keep the retry:** it doubles what an outage costs, in requests and in time the emails wait.
- **Leave the past days out:** less to read, but the morning's summary, which the page then shows too, would be poorer than the API's.
