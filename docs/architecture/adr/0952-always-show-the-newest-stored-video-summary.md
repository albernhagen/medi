---
title: Always show the newest stored video summary for an area, with its video's date
status: proposed; "only a summary in the current format is borrowed" amended by ADR-0975 (one from format 4 on, written for the whole region)
date: 2027-01-01
---

# ADR-0952: Always show the newest stored video summary for an area, with its video's date

Amends [ADR-0189](0189-video-summaries-per-county.md) (a video over 48 hours old shows nothing, and an opened page writes the summary the newest video lacks), [ADR-0273](0273-video-summary-as-labelled-lines.md) (a summary in an older format counts as not written), [ADR-0315](0315-forecasters-have-their-own-area-page-tabs.md) (the Tomer tab shows only with a summary, so every view asks for it) and [ADR-0321](0321-mountain-regions-and-the-rest-of-the-state.md) (the email's "Rest of" line is in the first block that has it). Ticket MEDI-907.

## Context

On 2026-12-31 Andy saw no Tomer tab on a saved area, although that day's video was stored. Andy: "Even if it's a couple days old, it should still show the last information and just date it appropriately." The page showed only a summary of the very newest video in the very newest format. A raised format, a new video, a refused answer, a used-up daily limit or a video over 48 hours old each hid everything. Which one it was that evening isn't known.

## Decision

- **The first of these that is stored is shown:** the county's summary of the newest video, another county's in the same [mountain region](../../features/mountain-regions.md) for that video, the county's newest earlier summary, the region's newest earlier summary. It comes with the video it is from, and with the newest video when that is another.
- **The county's own text counts in any format.** It is written again as before. When that answer is refused, the old text stays beside the count of failed tries, in `earlier`.
- **Only a summary in the current format is borrowed.** Since format 4 every county of a region is asked about with the same region and places, so the text is for all of it. A line that names the other county is left out.
- **The route asks Claude only when none of the four is stored.** The hourly job writes the rest.
- **A saved area always has the tab.** Without a summary it says so and links to the newest video. It never says that he said nothing. Only the Tomer view asks for the summary, since the tab no longer depends on the answer.
- **No age limit on the page.** The email leaves out a video over 7 days old, and Medi makes no new summary of one. Both are `MaxAge`, which was 48 hours.
- **The email's "Rest of" line comes from the newest video.** Areas in one email can now show different videos. The line still shows once a state, but in the newest video's block, and the first of those, not simply the first that has it.
- **The Admin page counts counties,** not areas: areas in one county share a summary, and the count is then one query with no place lookup.

## Options not taken

- Query a county's summaries newest first: Firestore needs a new composite index for it. The newest videos are listed instead and the county's documents are read by ID.
- One summary for each region: fewer requests, but it changes the stored key and every reader of it.
- Borrow older formats too: they were written for one county, and nothing stored says which lines are about it alone.

## Consequences

- A usual page view reads two small documents. An area with nothing stored can read about 500: its county in the newest 100 videos, and its region in the newest 14. An older summary than those is not found.
- A page opened after a format change shows the old wording until the job's next run, which may be the next morning.
- Two areas in one region can show the same text.
- An old summary's dates can be in the past. The video's date beside them explains them.
