---
title: Medi's API serves NOAA's snow map pictures, and the browser never asks NOAA
status: proposed
date: 2027-01-01
---

# ADR-0348: Medi's API serves NOAA's snow map pictures, and the browser never asks NOAA

## Context

The Maps tab will show snow depth and snow water over an area. NOAA's National Operational Hydrologic Remote Sensing Center (NOHRSC) makes that map every day. Its page refuses to be shown inside another site. The same data is a public ArcGIS map service with no key, which draws a picture for any box.

The browser could ask that service itself, as it does for the map's background. Checked on 2026-12-31, the service failed 2 of 18 requests when 6 ran at once, with status 500 and an HTML page. The same address worked when asked again.

## Decision

**The API serves the pictures.** `GET /snow/map/{layer}/{z}/{x}/{y}` answers one map tile, and `GET /snow/map/point` the depth and water at a point. Reasons:

- **One copy for everyone.** The analysis changes at most 4 times a day, so a tile fetched for one person serves all of them from memory.
- **Failures are hidden.** The API asks at most twice at once, tries a failed request once more, and passes on only a PNG of the right size.
- **No new host in the browser's rules.** The content security policy (which hosts a page may load from, [ADR-0169](0169-content-security-policy.md)) stays as it is.
- **Privacy.** NOAA sees Medi's server. It doesn't see who looks at which mountains.

**Zoom 4 to 7 only, 1024 pixels a tile.** At zoom 7 such a tile already shows every 1 km cell, so the web app enlarges it from there on. That leaves about 400 tiles a layer over the whole grid.

**Kept by the analysis's valid time.** Tiles and point answers have that time in their key. It is asked for at most once an hour for each layer, so a new analysis shows within an hour. When the check fails or takes over a second, the last known time is used, and a failed check is repeated after 15 seconds. A time NOAA last gave 24 hours ago or more is no longer used: both routes answer 502, so old pictures and dates are not served as current. An answer waits up to that second, and is not simply given the last time, because Cloud Run gives almost no CPU to a check that no request is waiting for. Old pictures are not cleared: nobody asks for them again, and the least recently used go first.

**Limits.** 32 MB of pictures and 2,000 point answers in memory, 2 requests to NOAA at once, and 5,000 a UTC day per process. Callers who want the same tile at the same time share one request.

**Water is checked against depth.** Depth comes in metres and water in millimetres. NOAA's service doesn't say so; it was found by comparing four places with measuring stations. If water is ever more than the depth, the answer has no water and the API logs it, because the unit has probably changed.

## Consequences

- Every tile counts toward a person's 140 requests a minute ([ADR-0172](0172-per-user-rate-limit-sized-from-page-requests.md)). Browsers keep a tile for an hour, which helps. The Maps tab must count its tiles.
- A browser can show a picture up to 2 hours older than NOAA's newest: an hour in the browser and an hour between checks.
- A restart empties the memory. The next person waits for NOAA, about 0.3 seconds a request, two at a time.
- The pictures use the API's own memory and traffic. Neither costs money at about 10 users.

## Options not taken

- **The browser asks NOAA:** less code. But every person would meet the failures, NOAA would learn each viewer's IP address and the area viewed, and the content security policy would need another host.
- **Pictures stored in a bucket by a daily job:** survives a restart, and needs a new data store and about 800 requests for each analysis, most of them for places nobody looks at.
- **A higher zoom:** more tiles with no more detail.
- **NOAA's grid file, drawn by Medi:** full control over colours, and much more code.
