---
title: The owner's daily digest quotes CAIC's Regional Discussion
status: accepted; its owner-only limit superseded by ADR-0144; its digest quote superseded by ADR-0191
date: 2026-12-27
---

# ADR-0102: The owner's daily digest quotes CAIC's Regional Discussion

Amends [ADR-0068](0068-caic-regional-discussion-for-one-account.md), which said nothing is fetched from CAIC on a schedule.

## Context

ADR-0068 lets one account, the one in `MEDI_CAIC_OWNEREMAIL`, read CAIC's Regional Discussion on the forecast page, and only when that person opens it. CAIC's terms prohibit automated reading. When Andy accepted that risk on 2026-12-26, the acceptance covered Andy's own daily email too: the text goes to Andy only. The digest (MEDI-177) is a scheduled job, so its read is a scheduled one, which ADR-0068 did not allow for.

## Decision

- The digest reads the discussion only while it writes the owner's email, and only when that person has a saved area with a current CAIC forecast. Everyone else's email has the link.
- It uses the same `RegionalDiscussionService` as the API, so robots.txt, the pause after a 401, 403 or 429, and the caches work the same way. CAIC's answers cover all of Colorado, so one run makes at most three requests, however many areas are saved: robots.txt, the outlines and the text. The owner gets at most one digest a day, so that is normally three requests a day.
- An expired discussion is not quoted. The email keeps the link, as it does when the read fails or is paused.
- Areas in the same region share one copy of the text in the email.

## Consequences

- The digest and the API are separate processes, each with its own cache and pause. After CAIC refuses one, the other can still ask until it is refused too: at most one digest run a day.
- The runs that wait for the day's avalanche forecast ask CAIC nothing, because the email isn't written yet. A failed send makes a later run read again.
- Unsetting `MEDI_CAIC_OWNEREMAIL` on the job stops the reads.
