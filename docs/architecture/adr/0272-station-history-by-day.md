---
title: Station history by day is fetched on request and kept in memory, one station at a time
status: proposed
date: 2026-12-31
---

# ADR-0272: Station history by day is fetched on request and kept in memory, one station at a time

## Context

An area's History view will show measured snow depth, new snow, snow water and low and high temperature by day, for a week, a month or a season (MEDI-682, part of the area history work in MEDI-673). Three sources hold such days:

- **SNOTEL** (the USDA's automatic snow stations) serves any range of its whole record in one request, checked at station 713 on 2026-12-30.
- **British Columbia** publishes hourly files that start on October 1: snow depth, snow water and air temperature ([ADR-0174](0174-bc-snow-stations.md), checked live on 2026-12-29 with about 2,160 rows). It also has a daily archive of snow water since 1967 ([ADR-0187](0187-bc-snowpack-against-normal.md)). The ticket says the hourly files hold 72 hours, which that live check contradicts.
- **Alberta** publishes snow water only as far as Medi reads it. Medi already saves its days ([ADR-0204](0204-save-alberta-snow-water-each-day.md)).

The ticket asks to look for British Columbia archives of past depth and temperature. The build could not: its sandbox has no route to the province's host.

## Decision

- **A new service, `snowpack.HistoryService`.** It takes a point and two dates (at most 366 days) and answers with one entry per day, the station's name, distance and elevation, and its source's credit. No route calls it yet.
- **Which station.** The measured depth chart's rule: the nearest within 25 miles with a depth or water reading in the range, among the 3 nearest. As in the season chart, all three networks are weighed together, and when a station fails no further station of that network is asked. The season chart's 50 miles is for percent of normal, a regional figure. Depth and temperature change too much over that distance.
- **New snow** is the day's depth minus the day before's, never below 0, and missing when either is missing.
- **Missing and unavailable are different.** A day with no reading is nil. A value the source doesn't publish for some days is also listed in `Unavailable`, with those days. The list ends at the station's today: a later day has no value of any kind and is never listed.
- **British Columbia's days** come from the season files from October 1 on, cut into days at UTC-8: the last depth and water, and the low and high when at least 18 of 24 hourly temperatures came in. Earlier days have the archive's snow water, which is downloaded (5.8 MB) only when a day of the range itself needs it, not for the day before that gives new snow. Their depth and temperatures are listed as unavailable. If the season files turn out to start later than October 1, the days before their first row are listed as unavailable too.
- **Nothing new is saved each night.** The season files keep the whole winter, so saving is only needed before they start again on October 1, 2027, and only if no archive exists. Checking that is a follow-up.
- **The cache holds days, not answers.** Each station's days are kept in memory for 30 days, and a range asks its source for one span covering the days not held. A week inside a month already asked for costs no call.
- **A day is asked for again after 3 hours** while it can change: today, a day that ended under 6 hours ago, and a day under 3 days old with a value missing, because stations report late. An answer with no value at all is also kept only 3 hours.
- **Caps.** At most 3 stations an answer, and 500 SNOTEL calls for history a UTC day per process. SNOTEL had no daily cap to share. British Columbia's and Alberta's calls count toward their adapters' caps of 300 and 600. The cache holds 100 stations and 800 days each, about 15 MB.
- **Memory in the British Columbia adapter.** Its cached tables of the depth, water and temperature files now also hold each station's days. That adds up to about 19 MB by late September (6.4 MB a file, measured with 160 stations and 365 days), on the live nearby stations route too. The precipitation file's table holds none, because history doesn't read it.

## Consequences

- A first question about a US station costs one or two calls (the station list, one data call); a season is about 90 KB.
- Past British Columbia winters show snow water only.
- A correction the source makes to an old day shows after 30 days or a restart, whichever is first.
- When today's refresh fails, the range that includes today fails for a minute, even though the past days are in memory.
- Around October 1 a British Columbia winter's depths and temperatures disappear from the source.

## Alternatives considered

- **Save every station's days nightly, like Alberta's.** SNOTEL and the province already keep them, so it would copy data nobody may ask for.
- **Cache each range's answer.** Simpler, but a week, a month and a season of the same station would each call the source, and every range ending today would be fetched whole again.
- **Guess the archive names (`SD_DailyArchive.csv`) and use them if they answer.** A wrong guess would spend calls from the province's cap on every retry, and a file in an unexpected unit or shape could show wrong numbers.
