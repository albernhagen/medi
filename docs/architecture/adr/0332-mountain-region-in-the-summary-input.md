---
title: The AI summary's input holds the point's mountain region, looked up at the rounded point
status: proposed
date: 2026-12-31
---

# ADR-0332: The AI summary's input holds the point's mountain region, looked up at the rounded point

Adds to [ADR-0074](0074-summary-input-bundle.md) (the bundle, the one bounded input the AI summary reads) and uses the region table of [ADR-0321](0321-mountain-regions-and-the-rest-of-the-state.md).

## Context

A forecast discussion covers a large area: the Grand Junction office writes for western Colorado and eastern Utah. The summary was told only a latitude, longitude and elevation. When the text gave one amount for the northern mountains and another for the San Juans, nothing said which was Red Mountain Pass's (MEDI-776).

## Decision

- **The bundle gets `mountainRegion`:** the name, corner of the state, other names and places from `internal/region`. It is left out when there is none. `BundleVersion` is 3.
- **A new port, `summary.LocationSource`,** filled by the cached location lookup. The API, the digest and `cmd/summarize` wire it.
- **The county is the rounded point's, not the exact one's.** Areas that share a summary are those with the same rounded point, time zone and avalanche zone. Asking about the rounded point gives them all the same region, even across a county line.
- **The share key does not change.** The region is content, not identity, and the key's version stays 1 (ADR-0308).
- **A failed lookup leaves the region out** and the summary is built as before.
- **The prompt says how to use it.** No code checks which region a number in the answer came from.

## Options not taken

- Use the county the caller already looked up, at the exact point: no extra call, but two areas either side of a county line would share one summary and disagree on its region.
- A lookup of the county alone: it would skip the elevation call that comes with the point lookup, but adds a second method to the location service for one caller.
- Work the region out from the saved area's name: names are the user's own text, and the bundle holds nothing about a user.

## Consequences

- One more cached location lookup for each forecast point: one OpenStreetMap and one USGS request, and one Open-Meteo call from the daily budget when USGS fails. An answer is cached for 30 days in memory, so the digest job pays it again each run that may make summaries.
- A summary's input is a little longer: the region (a few hundred bytes) and three rules in the prompt.
- A build where the lookup fails has a different hash from one where it works. A stored summary is still reused while it is from today and under 6 hours old.
- Stored summaries don't match the new input, so each is written again once it is 6 hours old or a new day starts, inside the same daily limits.
