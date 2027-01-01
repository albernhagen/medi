---
title: Store Chris Tomer's video summary as a takeaway and labelled lines, with a format number
status: proposed; "a bad takeaway refuses the answer" amended by ADR-0298 (asked once more, then the lines are kept without it); the fields amended by ADR-0321 (a line for the rest of the state); "an older format counts as not written" amended by ADR-0952 (its text shows until the new one is written)
date: 2026-12-31
---

# ADR-0273: Store Chris Tomer's video summary as a takeaway and labelled lines, with a format number

Amends [ADR-0189](0189-video-summaries-per-county.md): its one text of at most 120 words, and its rule that a failed check refuses the whole answer. The rest of ADR-0189 stands: one summary per county, who writes it, and the daily limits.

## Context

ADR-0189 stores what the newest video says for a county as one paragraph. Andy read a live one and could not tell what mattered: dates, amounts and doubts ran together (MEDI-667). The page and the email need the parts on their own, and summaries are already stored in the old shape.

## Decision

- **Fields.** Claude answers with a takeaway, up to 4 storms (dates and a few words), and four optional lines: amounts, what the forecast depends on, what changed since his last video, and wind and temperature. The limits are in the [feature doc](../../features/tomer-video-summary.md).
- **Checked one by one.** Each field goes through every check: no markup or link, no amount and no quoted phrase that isn't in the transcript. A bad optional field is dropped and logged; a bad takeaway refuses the answer, as before.
- **Stored in the same document.** `videoSummaries/{videoId}-{hash of the place}` keeps `text` for the takeaway and gains `storms`, `amounts`, `dependsOn`, `changed`, `windAndTemperature` and `format`. A service still running the old code reads the takeaway from `text`.
- **A format number.** New documents have format 2. A document with any other number, or none, counts as not written, also when it is empty or was given up on, so it is written again once inside the existing limits. The fingerprint in `videoSummaryRuns/{videoId}` starts with the format, so an old mark doesn't hide old summaries.
- **The API adds fields.** `GET /areas/{id}/video-summary` keeps `summary`, now the takeaway, and adds the lines. The web and the API deploy separately, and each works with the other's older version.

## Options not taken

- Parse labels out of one text: a missing or reworded label would mix the lines up.
- Convert old documents: the old paragraph doesn't hold the parts. A video is shown for 48 hours at most, so writing again costs one request a county, once.
- Show the old paragraph until the new one is written: it is the text the change is meant to replace.
- Drop only the bad storm from the list: the list would look complete with a storm missing.

## Consequences

- For the first run after the change, each county with a current video costs one more of the day's 15 requests, and a county past the limit shows nothing until its summary is written.
- The block is longer in the email. At every limit at once, 25 busy areas show 7 or 8 short blocks before the 100 KB limit, where it was 11 or 12 without this block; the rest are named in one line, as before.
- Changing the fields again means raising the format number.
