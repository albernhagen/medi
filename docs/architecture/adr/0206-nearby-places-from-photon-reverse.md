---
title: Nearby named places come from Photon's reverse search with USGS elevations, and the forecast page uses the Areas map
status: proposed
date: 2026-12-30
---

# ADR-0206: Nearby named places come from Photon's reverse search, and the forecast page uses the Areas map

## Context

MEDI-306 puts a small map, a station table and nearby places that can be saved on every forecast page. The API can find a place by name (ADR-0114) and list places users saved within a mile (ADR-0135), but not the named peaks, passes and ski areas around a point. ADR-0203 loads MapLibre GL only on the Areas page.

## Decision

- **`GET /places/around` asks Photon's reverse search**, the service place search already uses, for peaks, passes and ski areas within 10 miles. It is a second method on the same `places.Provider` port and the same client, with its own cap of 1,000 calls a UTC day per API process, so opening forecasts can't use up place search's 2,000. The domain keeps the 5 nearest in the US and Canada.
- **Elevations come from USGS**, asked for the 5 places at once through a new `ElevationProvider` port. There is no fallback to Open-Meteo, whose daily calls are kept for forecasts: a missing elevation is `null`. One API process makes at most 2,500 of these requests a UTC day.
- **Each point's answer is kept for 24 hours**, by point rounded to 4 decimals, so a page load makes one request to Medi's API and usually none outside.
- **The forecast page draws the same map as the Areas page** (`zone-map.tsx`), so ADR-0203's library now loads on two pages. On the forecast page it loads only once the map nears the screen.

## Consequences

- Photon sees the rounded coordinates of points people open, from Medi's servers, with nothing about who opened them. Nominatim and USGS already do.
- Photon gets at most 3,000 requests a day from one API process, up from 2,000: 9,000 from the 3 instances ADR-0140 allows, about 6 a minute.
- A forecast page makes 13 API requests, one more than before.
- OpenStreetMap decides which places have names and which are missing.
- Rejected: Nominatim or the Overpass service (one request a second, or a shared server not meant for page loads); asking `GET /location/forecast-point` for each place's elevation (five Nominatim calls a page, over its usage policy); searching by name through `GET /places/search` (it needs a name).
