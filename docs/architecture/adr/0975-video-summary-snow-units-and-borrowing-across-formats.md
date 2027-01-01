---
title: Leave out snow amounts with no unit, and borrow a region's summary from any format written for the region
status: proposed
date: 2027-01-01
---

# ADR-0975: Leave out snow amounts with no unit, and borrow a region's summary from any format written for the region

Amends [ADR-0952](0952-always-show-the-newest-stored-video-summary.md) (only a summary in the current format is borrowed). Ticket MEDI-985.

## Context

The email of 2027-01-01 said "Kicking Horse: 10 by the close of Jan 9", which could be inches or centimeters. It also had a How much line that only said no amount was given. A new prompt raises the summary format, so the newest video's summaries are written again. Until then a county's own text still shows, but under ADR-0952 another county in its mountain region could no longer borrow it.

## Decision

- **A snow amount has its unit beside it.** The prompt allows adding one only when the transcript makes it clear. Code leaves out each sentence, or part at a semicolon, with a snow amount and no unit. It never cuts only the number. When a part it would leave out holds a condition ("only", "if", "unless", "otherwise"), the whole line goes, so an amount that stays can't read as certain. A takeaway that loses a sentence is asked for once more; what is left of it is kept only when the second answer gives no takeaway either.
- **A summary from format 4 on can be borrowed** by another county in its region: since format 4 every county of a region is asked about with the same region, so the text is for all of it. A summary in the current format comes first. When a rewrite gave no text, the text it was to replace is borrowed only if it is from format 4 on. Its format is stored beside it (`earlierFormat`, a new field of the summary document). Text with no stored format is not borrowed.
- **The summary format is 5.**

## Options not taken

- Keep borrowing the current format only: every format change would blank borrowed blocks until the job's next run.
- Check stored text again when it is shown: it would blank lines before a new summary replaces them.
- Add "inches" in code: Medi can't tell which unit he meant, and he talks about Canadian ski areas too.

## Consequences

- A county may show a line written under the older rules, with a bare amount, until it or a neighbor is written again. A video older than the newest one is never written again.
- A later format that changes whom the text is for must raise `regionFormat` with `CurrentFormat`.
- Telling a bare amount from another number is a word list. It can miss one, or take out a sentence whose number was not snow.
