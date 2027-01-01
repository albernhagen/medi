---
title: Tell the video summary the area's mountain region from a checked-in table, and keep the rest of the state apart
status: proposed; the block that shows the email's "Rest of" line amended by ADR-0952 (the newest video's, and the first of those)
date: 2026-12-31
---

# ADR-0321: Tell the video summary the area's mountain region from a checked-in table, and keep the rest of the state apart

Amends [ADR-0273](0273-video-summary-as-labelled-lines.md) (the fields of a video summary) and [ADR-0298](0298-recover-from-a-refused-video-takeaway.md) (an answer with no takeaway is always asked for again). The rest of both stands.

## Context

Claude was told only an area's county and state. Chris Tomer never names counties: he names ranges, corners of the state, passes and ski areas. Whether "the southern mountains" is Red Mountain Pass rested on what the model happens to know. What he said for the whole state also counted for the area, so a forecast for Steamboat could show under Red Mountain Pass (MEDI-775).

## Decision

- **A table in the code.** `internal/region` maps a county to one mountain region, with its corner of the state, its other names and its well-known places. It is a domain package with no I/O. Medi's own morning summary will use it too, so it holds nothing about video.
- **The request carries it.** Claude gets the area's region and the state's other regions with their places. A county that isn't in the table is asked about with its county and state, as before.
- **A new field, `restOfState`.** What he says for the state's other regions goes there and in no other line. It goes through every check the other lines do, and is dropped alone when it fails one or when one of the area's lines already holds the same words.
- **It may stand alone.** When he speaks only of other parts of the state there is nothing to say for the area, so an answer with `restOfState` and nothing else needs no takeaway. If that one field fails its check, the answer is asked for again like a bad takeaway. For a county that isn't in the table the field always fails.
- **Shown as "Rest of Colorado".** The API sends the state's name beside the field, so the page needs no lookup of its own. The email shows the line once a state, in the first block that has it.
- **Format 4.** Stored summaries in format 3 are written again, inside the same daily limits.

## Options not taken

- Look the region up over the network: a call that can fail, for facts that don't change.
- Let Claude work the region out: that is what went wrong.
- Use avalanche zones: CAIC redraws and renumbers them (ADR-0189), and forecasters don't use their names.
- One summary for each region instead of each county: fewer requests, but it changes the stored key and every reader of it. The regions make it possible later.
- A second request for the rest of the state: it would double the requests, and the first answer already reads the whole transcript.

## Consequences

- Each request is about 1,000 tokens longer: the longer instructions, and the regions of the state. The longest transcript sent (48 KB) still fits under the 64 KB prompt cap. One that needs so much JSON escaping that it does not fit costs the county its summary, and the run goes on.
- The table is kept by hand. A wrong county or place puts his words under the wrong label. What was checked, and what was not, is in [mountain regions](../../features/mountain-regions.md).
- The first run after the change writes each county again, once, for a current video.
- Two areas in different regions of one state have different lines for the rest of it. The email shows only the first.
