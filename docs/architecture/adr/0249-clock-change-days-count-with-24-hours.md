---
title: A clock change day is whole with 24 hours, and the glance route drops its gust and temperatures
status: proposed; the peak gust it kept for the email is gone since MEDI-638, only the good-snow flag's stays; ADR-0269 replaces its day rows for the glance's three days, and brings a high and low back there
date: 2026-12-31
---

# ADR-0249: A clock change day is whole with 24 hours, and the glance route drops its gust and temperatures

## Context

The daily chances of snow ([ADR-0052](0052-ensemble-probabilities.md), [ADR-0156](0156-per-day-snowfall-ranges-from-member-day-totals.md)) and the Areas page's freezing level count a day only when the answer has every hour of it, taken as 23 or 25 on the days the clocks change.

Open-Meteo's response format points to a different list. A response has one `utc_offset_seconds` and evenly spaced hours (its `openmeteo` client package builds every time from the two), so each day has 24 rows. A 25-hour day then never has enough rows, and a 23-hour day has one too many for the chances, so both go blank (MEDI-557).

This is read from the format. No response for a clock change date has been recorded, because the build could not reach Open-Meteo.

Separately, [ADR-0132](0132-area-glance-reads-the-saved-forecast.md) put the peak gust and today's high and low in each area's glance. The web stopped reading them from the glance route in PR 651, and the daily email reads only the peak gust, from the weather service.

## Decision

A day is whole when its rows run to 23:00 and there are at least 24 of them, or 23 on a 23-hour day. A member or model still counts only when it has a value in every one of those rows.

This replaces "every hour of that local day (23 or 25 on a clock change)" in ADR-0052 and ADR-0156. The rest of both stands.

`GET /areas/{id}/glance` no longer sends `peakGust`, `highF` or `lowF`, and the weather service no longer works out the high and low. It still works out the peak gust for the email and the good-snow flag. This replaces ADR-0132's high and low, and its peak gust on the route. The rest of ADR-0132 stands.

## Consequences

- Both clock change days show chances of snow and a freezing level.
- An answer with a local clock's 23 or 25 rows counts too, so the rule holds if Open-Meteo starts sending those.
- On those two days the total is over the 24 rows sent, which is one hour more or less than the local day.
- How hours are labelled after a clock change is not changed here.
