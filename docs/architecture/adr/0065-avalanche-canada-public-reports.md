---
title: Avalanche Canada public reports come from one cached list for Canada, without the poster
status: accepted; its 30-minute list in memory and its leaving out of the caught count superseded by ADR-0287, and its own section on the page by ADR-0358
date: 2026-12-26
---

# ADR-0065: Avalanche Canada public reports come from one cached list for Canada, without the poster

## Context

Backcountry users post what they saw to Avalanche Canada's Mountain Information Network (MEDI-77). `GET https://api.avalanche.ca/min/submissions?fromdate=` returns every report in Canada from a day on: 172 reports and 270 KB for 7 days on 2026-12-26, in under a second. It has no point filter. Each report carries its poster's user id and username, and free text from a stranger. Andy approved using Avalanche Canada on 2026-12-26; its data sharing policy lists this network as "coming soon", with no terms of its own beyond crediting Avalanche Canada with a link.

## Decision

- A second call on the `avcan` adapter, behind its own port (`CanadaReportsProvider`) and its own domain service (`ReportsService`), apart from the forecast service, so a failure in one never touches the other.
- Medi fetches the whole country once and keeps the decoded list for 30 minutes, shared by every point and by simultaneous requests; each request filters it for its point (50 km, 7 days, newest first, at most 20, with the total found). The point never leaves Medi.
- Only Canadian points, by the offline time zone, cause a call. Any other point, or a failed lookup, gets an empty list.
- The poster's user id and username, photos and the caught and incident counts have no field in Medi's types, so they are dropped while decoding and never stored, logged or returned.
- `GET /avalanche/reports` is its own signed-in route, and the page streams its own section, so the reports load after the forecast and never hold it up.

## Consequences

- The outbound load is at most one call per 30 minutes, whatever the traffic.
- A report can be up to 30 minutes late on the page.
- If Avalanche Canada adds a point filter or changes the shape, only the adapter and its tests change.
