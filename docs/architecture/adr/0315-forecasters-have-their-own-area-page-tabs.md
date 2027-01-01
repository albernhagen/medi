---
title: The weather office and Chris Tomer have their own tabs on the area page, and the rate limit is 140
status: proposed; when the Tomer tab shows, and every view asking for the video summary, superseded by ADR-0952 (a saved area always has the tab, and only its view asks); its list of views superseded by ADR-0959
date: 2026-12-31
---

# ADR-0315: The weather office and Chris Tomer have their own tabs on the area page, and the rate limit is 140

This changes the list of views in [ADR-0262](0262-area-page-as-five-views-of-one-address.md) and the limit in [ADR-0172](0172-per-user-rate-limit-sized-from-page-requests.md) and [ADR-0263](0263-rate-limit-run-counts-the-owner-check.md). The rest of all three stands.

## Context

Andy asked on 2026-12-31 for the weather office's discussion "(if available)" and Chris Tomer on their own tabs, and for another name for Weather (MEDI-757). A tab shows only when its view has something for the place. For these two, only a call says so: Environment Canada's town forecast for a Canadian point, and the video summary for a saved area. The video call can take several seconds when Claude has to write a county's summary.

## Decision

- **Seven views:** `view=overview|charts|avalanche|discussion|tomer|snowpack|history`. `view=weather`, the old name, opens Charts.
- **Every view asks whether the two tabs exist.** A US point with a forecast always has Discussion, because an NWS office writes one for every part of the US, so it costs no call. A Canadian point costs the town forecast call and a saved area the video summary call. The API caches or stores both answers.
- **The page doesn't wait for them.** The tab's place in the row is held empty and the tab streams in. Only an address that names one of these views waits for its answer, because the server can't pick the view without it.
- **The per-user rate limit goes from 120 to 140 requests a minute.** The guarded run of ADR-0263 (save and rename five areas, 36 seconds apart) is now at most 18 requests to open an area, 38 to save it with five nearby places and 11 to rename it: 67, or 134 a minute. `apps/api/cmd/api/ratelimit_test.go` replays it.

## Consequences

- A saved area's view makes one more request than before, and a Canadian one's Charts, Snowpack and History views two.
- One account can send 140 requests a minute, and up to 280 within a few seconds around a window's end. The daily caps on Claude and Open-Meteo still stop any spend past them. Opening any view of a new county's area can now use one of the day's 15 video summary requests; before, only the Weather view did.
- Without JavaScript a tab that streams in late doesn't show. Its address still opens it.

## Alternatives considered

- **Wait for both answers before the page shows.** The first opening of an area could wait several seconds for Claude before any forecast.
- **Always show both tabs.** Andy asked for the discussion only if available, and an empty view is a dead end.
- **Keep the limit at 120.** The guarded run passes it by 14 requests.
- **Have the API say in one answer which views an area has.** It saves the two calls, and changes the API and what it reads for every page. Worth doing if a third such tab comes.
