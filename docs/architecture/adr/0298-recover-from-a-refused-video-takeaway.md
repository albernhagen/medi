---
title: Ask again when a video summary's takeaway is refused, then show the lines without it
status: proposed; "a missing takeaway is asked for again" amended by ADR-0321 (not when he speaks only of the rest of the state); "two tries a county and video" amended by ADR-0971 (the job keeps trying every 3 hours); when the second request is made amended by ADR-0982 (after every other first request)
date: 2026-12-31
---

# ADR-0298: Ask again when a video summary's takeaway is refused, then show the lines without it

Amends [ADR-0273](0273-video-summary-as-labelled-lines.md) (a bad takeaway refuses the whole answer) and [ADR-0189](0189-video-summaries-per-county.md) (an answer of "nothing said about this state" is final). The checks themselves don't change.

## Context

The email of 2026-12-31 had no "What Chris Tomer says" for Red Mountain Pass in Ouray County, Colorado, while two other Colorado counties had one from the same video (MEDI-772). Tests show three ways a county ended with nothing although the video covers its state:

- Its takeaway failed a check in two answers. The good lines went with it, and the county was never asked about again. The amount check can refuse a correct sentence, so this can happen to a good answer.
- Claude answered once that the county isn't covered. That was final.
- The place lookup answered without a state. The county was skipped, and the run still counted as complete.

The production log named neither the county nor the reason, so which one it was can't be told.

## Decision

- **One more request in the same run when the takeaway fails.** The system prompt gets one fixed sentence with the name of the broken rule. It never holds the refused text or anything from the transcript.
- **Then the lines without a takeaway.** If the second answer gives no takeaway, the lines that passed are stored and shown: its own, or else the first answer's. This is final for the video. `text` in `videoSummaries` is then empty beside other lines. This decision doesn't raise the format number, which is 3 since MEDI-773: a stored summary means what it did.
- **"Not covered" is doubted** when the video has a summary for another county in the same state. It counts as a failed try. The job checks this again at the end of a run, because the other county may come later in the list. The county's failed tries from before that answer still count: `failedBefore` in `videoSummaries` keeps them.
- **Two tries a county and video,** as before. A try is now up to two requests, inside the same daily limits of 15 and 40.
- **A lookup without a state isn't complete,** so the next run asks again.
- **The log names each county with its outcome and the broken rules.** A rule is fixed text: the amount that failed is no longer logged, because it is a piece of the answer.

## Options not taken

- Loosen the amount or quote check: an amount he didn't say must never show.
- Send the refused sentence back to Claude: it can repeat words from the transcript, which would then stand among Medi's instructions.
- Show a line that the takeaway could not be checked: it says nothing about the snow.
- Ask again for the other lines too: a missing line costs the reader less than a request costs the day's 15.

## Consequences

- A county whose answers all fail costs up to 4 of the day's 15 requests, where it was 2. On a bad day, other counties can wait for the next UTC day.
- A saved point that never has a state in its lookup makes the job look up the points again every hour while a video is current, at most 60 requests to Nominatim an hour.
- The web and the API deploy separately. An older page shows nothing for a summary without a takeaway, as it did before.
- `videosummary.Store` has one more read, all summaries of one video. It runs only after an answer of "not covered".
