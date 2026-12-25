---
title: Fall back to Open-Meteo's elevation model when USGS fails, within the shared daily budget
status: proposed
date: 2026-12-25
---

# ADR-0061: Fall back to Open-Meteo's elevation model when USGS fails, within the shared daily budget

## Context

Every forecast starts by asking USGS (the Elevation Point Query Service) for the point's elevation, and the weather models are asked for the forecast at that elevation. When USGS is slow or down, the whole forecast fails even though the models are fine. On 2026-12-25 a new point at Rogers Pass failed after 29 seconds with a USGS 504; the web page gives up at 20 seconds. The MEDI-129 cache keeps USGS answers for 30 days, which helps repeat views only.

Open-Meteo has a free elevation API on the host Medi already calls (`/v1/elevation`), answering in metres from a 90 m grid. It draws on the same free-tier daily limit as the forecast ([ADR-0048](0048-open-meteo-cache-and-daily-call-cap.md)).

## Decision

- **A second elevation port.** The location service gets a `FallbackElevationProvider` port beside its USGS `ElevationProvider`. Open-Meteo's elevation client implements it. USGS stays the first choice.
- **USGS times out after 8 seconds**, so the fallback has time to answer inside the web page's 20 seconds. The fallback call itself gives up after 4 seconds. Other calls keep their timeouts.
- **Coverage first.** The fallback is asked only for a point whose place lookup names the US or Canada. A failed place lookup or a place with no country never calls it.
- **One budget.** Each fallback call spends 1 weighted call from the one shared `DailyBudget`. A used-up budget or Open-Meteo's daily-limit 429 means no call, and the 429 stops every Open-Meteo caller until midnight UTC, as for the forecast. A minute or hour 429 pauses elevation calls by the forecast's rule.
- **Short memory for the fallback.** A fallback elevation is kept 1 hour, a USGS elevation 30 days, a failure 1 minute.
- **Say where it came from.** The domain point carries `ElevationSource` (`usgs` or `open-meteo`); `GET /weather/forecast` returns it as `point.elevationSource`, and the page shows a fallback as "about N ft" with a note naming the source.
- **Both fail: today's error.** The USGS error is returned unchanged.

## Consequences

- The forecast stays up while USGS is down, for points in the US and Canada.
- A fallback forecast is for an elevation that can be hundreds of feet off on steep ground; the page says so.
- While USGS is down, each new point costs 1 more Open-Meteo call, inside the cap.
- Rejected: no fallback (the outage that started this); a Canadian elevation service (out of scope, and it would not help US points); a second budget for elevation (ADR-0048 requires one shared count against the free tier); keeping the fallback for 30 days (would hide the better USGS value long after USGS is back).
