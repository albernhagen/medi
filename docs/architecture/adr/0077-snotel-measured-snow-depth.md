---
title: Measured snow depth comes from the nearest SNOTEL station through the AWDB REST API
status: proposed
date: 2026-12-27
---

# ADR-0077: Measured snow depth comes from the nearest SNOTEL station through the AWDB REST API

## Context

Medi shows what weather models think is on the ground, not what was measured. SNOTEL is the USDA Natural Resources Conservation Service (NRCS) network of about 900 automatic snow stations in the mountains of the western US and Alaska. They report daily snow depth in inches. The NRCS Air and Water Database (AWDB) REST API (`https://wcc.sc.egov.usda.gov/awdbRestApi/services/v1`) serves the station list and each station's daily values over HTTPS with no key. The whole list of active SNOTEL stations that report snow depth is about 400 KB and takes about 2 seconds; one station's 30 days is about 2 KB (checked live on 2026-12-27).

## Decision

- **A new route, provider and domain service.** `GET /snow/depth?latitude=&longitude=` on the signed-in group, on a new adapter `internal/providers/snotel` and a new domain package `internal/snowpack`, which owns the `Provider` port.
- **Nearest by straight-line distance.** The service fetches the whole station list once and picks stations by great-circle distance, at most 25 miles away. Elevation and aspect are not weighed: the answer names the station, its elevation and its distance, so the reader can judge.
- **Fall back for empty stations.** When the nearest station has no reading in the 30 days, the next nearest is asked, at most 3 stations. When none has a reading, the nearest comes back with every day `null`.
- **No station in range is a 404 `no_station`.** That is normal in Canada and the eastern US, not a failure. A provider failure on the list or the nearest station is a 502 `source_failed`; a fallback station that fails is skipped.
- **Pass numbers on unchanged.** A missing day, skipped or `null`, is `null`, never 0. A value below 0 is dropped as missing. Nothing is smoothed or corrected. The 30 days end on the station's today, in the fixed UTC offset AWDB dates its values in (`dataTimeZone`), so the last day is often `null`.
- **Caps.** The station list is cached for 24 hours and each station's days for 1 hour, in `internal/ttlcache` with one call at a time per key; at most 1,000 station entries. A failure is remembered for 1 minute. When a station list refresh fails, the old list is served and retried after 10 minutes. Bodies are capped at 8 MB (list) and 1 MB (days), requests time out after 15 seconds, and a redirect off HTTPS is refused.

## Consequences

- A point in the western US or Alaska gets 30 days of measured depth from a named station, at most 4 outbound calls when nothing is cached (the list and 3 stations), and none for a repeat within an hour.
- The nearest station can be far below or above the point; the answer shows its elevation rather than hiding the gap.
- AWDB has no published rate limit or terms beyond being a public USDA service. A new station-day cache entry costs one call, so a client sweeping many points could cost up to about 900 calls an hour, one per station. That waits on the per-client rate limit (R3).

## Alternatives considered

- **AWDB's older SOAP web service.** Same data, harder to call and parse.
- **The NRCS report generator (CSV by URL).** Meant for people; its URL format is not a stable API.
- **Ask AWDB for stations near the point.** The REST API has no distance search, so the list would still be filtered here; one cached list is cheaper.
- **Weigh elevation when picking the station.** Better match for high points, but needs the point's elevation (one more call) and a rule to argue about; left for later.
