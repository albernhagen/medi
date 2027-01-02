---
title: One summary of Chris Tomer's newest video per county, written by the video job
status: proposed; its one text of at most 120 words and "an answer is refused" rule amended by ADR-0273 (a takeaway and labelled lines, each checked on its own), and its rules for "nothing said" and for an answer that can't be used by ADR-0298; its 48-hour limit, and when an opened page writes a summary, superseded by ADR-0952; "15 of the day's 40 requests", "one request a county" and "at most 10 a run" amended by ADR-0982 (24 of the 40, one request a mountain region, no limit a run)
date: 2026-12-30
---

# ADR-0189: One summary of Chris Tomer's newest video per county, written by the video job

## Context

MEDI-408 shows what Chris Tomer's newest video says for each saved area, on the forecast page and in the daily email. The transcript is already stored ([ADR-0146](0146-video-transcripts-from-gemini.md)). Claude picks out and shortens the part for the area, inside the cap of 40 Claude requests a day that every feature shares ([ADR-0079](0079-claude-daily-cap-in-firestore.md)).

The email goes out at 5:30 AM and never calls Claude, so its summary must be written the day before, also for an area nobody opened. The ticket proposed one summary per avalanche zone. In Colorado that does not work: CAIC redraws its zones and gives them new numbers, and avalanche.org names them all "CAIC zone", so a summary stored under one afternoon's zone may not be found the next morning.

## Decision

- Areas in the same county, state and country share a summary, from the same reverse lookup the forecast uses. With no county, the state alone is used. With no state, there is no summary.
- The domain package `internal/videosummary` owns the prompt, the checks and the rules. It reads transcripts from `videoTranscripts`, asks Claude through `summary.Summarizer`, and keeps summaries through its `Store` port (`internal/videosummary/firestorevideosummaries`) as `videoSummaries/{videoId}-{hash of the place}`.
- The `videoforecast` job writes missing summaries after its transcript step, for the counties of every saved area: at most 10 a run, stopping when Claude or Firestore fails. A county whose answer can't be used is passed over, and after two such answers that video counts as having nothing for it. An area saved later gets its summary when it is opened, through `GET /areas/{id}/video-summary`. The digest only reads.
- "Nothing said about this state" is stored as an empty text, so it is asked once.
- Video summaries use at most 15 of the day's 40 Claude requests, counted in `videoSummaryCalls/{YYYY-MM-DD}` as well as in the shared `claudeCalls`.
- A video over 48 hours old shows nothing.
- An answer is refused when it has markup or a link, or a number that is not in the transcript (dates aside). It is cut at a sentence when it is over 120 words.

## Options not taken

- Group by avalanche zone: see above.
- One summary per state: it can't put the area's own mountains first.
- Let the digest call Claude: a slow or failed request would hold up the email.

## Consequences

- One more route and three Firestore collections. Nothing they replace can go: the transcript was stored for this.
- The job needs the Claude key and reads the points of saved areas, without users or names. It asks Nominatim for each distinct point, at most one a second and 60 a run, and only when there is a current video and the saved points changed since a run that wrote them all (`videoSummaryRuns`).
- With more than 10 counties a day's email can miss a summary until the next hourly run writes it. With more than 15, some wait for the next UTC day.
- Old summaries stay in Firestore, about 1 KB each.
