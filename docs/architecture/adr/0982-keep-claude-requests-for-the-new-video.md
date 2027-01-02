---
title: Keep Claude requests for Chris Tomer's new video, and ask once a mountain region
status: proposed
date: 2027-01-02
---

# ADR-0982: Keep Claude requests for Chris Tomer's new video, and ask once a mountain region

Amends [ADR-0189](0189-video-summaries-per-county.md) (15 requests a day, one a county, at most 10 a run), [ADR-0298](0298-recover-from-a-refused-video-takeaway.md) (the second request follows the first at once) and [ADR-0971](0971-video-summaries-as-structured-output-and-retries.md) (late retries stop at 5 of the 15). Ticket MEDI-989.

## Context

On 2027-01-01 Chris Tomer's new video got no summary for any area, though the job ran hourly and worked. The day's 15 requests for videos were most likely gone before the video came out at 15:59Z, spent on refused answers and retries for the video of Dec 31. This was inferred from the shared daily count; nobody read the logs.

A UTC day holds both the morning's catch-up for yesterday's video and the new one. With areas in 8 counties, a video costs 8 requests, or 16 when every answer is asked for twice. ADR-0971 limited only retries on a later day. First tries, rewrites after a change of format and opened pages could still use all 15.

## Decision

- **One pass is kept for the new video.** A pass is one first request for every saved region or county. Work for a video from an earlier UTC day (first tries, retries, rewrites) stops when only a pass is left of the day's requests. So do opened pages, until the new video's first pass is done; then they may use what is left. From 15:00 in Denver nothing is kept: the job's last run starts at 14:05 and ends within 10 minutes. A test compares that hour with the schedule in Terraform.
- **The job stores how far it is.** The API can't work out cheaply what a pass takes: that needs a place lookup for every saved point. So the job writes two numbers in the document it already keeps for each video, `videoSummaryRuns/{videoId}`: `asks`, the requests of one pass, and `waiting`, how many are still to come. A saved point whose county could not be looked up counts as one in both. Without the numbers, an opened page asks for nothing until the job's next run.
- **Videos may use 24 of the shared 40 requests,** up from 15. The shared cap stays 40, which leaves at least 16 for Medi's own area summaries.
- **Counties in one mountain region share one request.** The prompt already describes the region, not the county. Each county still gets its own stored summary. A line that names the county Claude was asked about is left out for the others. When that leaves a county nothing, it counts as a refused try, and the next run asks about that county. A county saved later takes its region's stored answer with no request.
- **First requests before second ones.** A run makes every first request before it asks anyone again. The limit of 10 counties a run is gone: with 24 requests a day it would only leave counties for the next run while others are asked twice.

## What it can cost

At 40 requests a day with about 20,000 input tokens each, and every answer at its limit (24 of 5,120 output tokens, 16 of 3,072), a 30-day month costs about $4.98 on `claude-haiku-5-5`, where it was $4.70, and a 31-day month about $5.15. The brief allows about $5. A full video answer is about 1,000 tokens, so a real month costs much less. A test does this sum for 30 days.

## Options not taken

- A higher shared cap: the brief's $5 rests on it.
- A fixed number kept for the new video: too few with many counties, and too many with two.
- The API counts the saved regions itself: up to 60 lookups at Nominatim, one a second, for one page view.
- The day's count kept apart for each video: two counts to read in one transaction, for the same result.

## Consequences

- With areas in 24 regions or more, nothing is left for an earlier video until the job's last run is over, and a 25th region waits for the next UTC day.
- The second request still comes in the same run, but no longer right after the first. When a run stops on a limit or an outage, the lines that passed in a first answer are stored without a takeaway.
- When every place lookup fails, the job can't store the numbers for a new video, so an opened page shows an older summary until a later run works or the day's last run is over.
- An automatic retry after a network error counts as a request, as before. When earlier work has used all but the pass, each such retry during it takes the request of another county, which then waits for the next UTC day.
- One wrong answer now shows in every county of a region. Before, a county with no summary already showed its neighbor's.
