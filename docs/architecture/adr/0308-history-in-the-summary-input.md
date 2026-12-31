---
title: The AI summary's input holds the last 7 days, for change over time only
status: proposed; where the history is joined to the summary (`cmd/api`) changed by ADR-0313 (`internal/history`, for the API and the digest)
date: 2026-12-31
---

# ADR-0308: The AI summary's input holds the last 7 days, for change over time only

Adds to [ADR-0074](0074-summary-input-bundle.md) (the bundle, the one bounded input the AI summary reads) and uses the stored days of [ADR-0290](0290-area-history-route.md) (`GET /history`).

## Context

The summary knew only today and the next 2 days, so it could not say "third day at Considerable" or "first new snow in 5 days". Medi stores past avalanche forecasts and reads measured days from snow stations (epic MEDI-673, area history). Danger is a safety matter: the summary must never pass an old rating off as today's, or claim a trend from too few days.

## Decision

- **The bundle gets a `history` section with 7 days:** the danger by elevation band, the problems listed, and the station's new snow, depth, low and high. Each current problem also gets its first listed day and its days in a row. A missing value is null, never Low or 0.
- **A new port, `summary.HistorySource`.** `cmd/api` joins it to the service behind `GET /history`, because `internal/history` already imports `internal/summary`. It calls no avalanche center and no weather model.
- **The 7 days end the day before the one the current avalanche forecast is for.** In the evening Colorado's forecast is already for tomorrow. Ending the days at yesterday would leave today out of a count of days in a row.
- **Code counts the problem runs.** A day with no stored forecast ends a run, and the run is then marked as maybe longer.
- **Fewer than 3 days means no trend,** decided in code for danger and snow apart. Danger history starts when Medi began to store it, while a station has years. Without a danger trend the problem runs are left out.
- **No current danger rating means no danger trend either,** also decided in code. When the avalanche read fails, or the forecast is missing, expired, off-season, a summary, link only or rates no band for its day, the past danger and problems are left out. Otherwise the model could say that danger went down, or give an old level as today's. The station's days stay.
- **The prompt limits the use:** only change over time, no danger level from history that the current forecast doesn't give, and no word about a trend when none is available. The ride and avoid checks in code never read the history.
- **It is read at the exact point,** like the current avalanche forecast, because rounding could put an area in the next zone. Two areas that share a summary can then differ in their nearest station, so the section leaves out the distance.
- **`BundleVersion` goes to 2, but the share key (which names the stored summary) no longer follows it.** It has a version of its own, still 1. Following it would have made a new Claude call for every area on the day this ships.

## Consequences

- No more Claude calls: one per summary, remade only by the rules of [ADR-0117](0117-avoid-list-in-code-and-fewer-summary-calls.md). The history is in the input hash, so a change in it counts as a changed input.
- About 2.7 KB more input with 4 problems a day. The caps of 40 requests a day and 64 KB a prompt stay, so the monthly limit of about $4.30 does too.
- Each summary request reads 7 days of history first, at most 35 document reads unless a center issued twice. They count against the 50,000 days a UTC day that `GET /history` has. When those are used up, or the read fails, the summary is made without history.
- A slow snow station can hold up a summary by up to 12 seconds, until its days are cached. The summary is then made without them.
- "In a row" reaches back 7 days at most, so a problem listed all season reads as "at least 8 days".
- The model itself counts the days at a danger level, such as "third day at Considerable", from the 7 listed days. A wrong count is possible; the page shows the center's own rating beside the summary.
- The daily email shows summaries the API stored, so it has the same text. `cmd/summarize`, run by hand, has no Firestore and says no trend is available.

## Options not taken

- Read the whole season for each problem's first day: 250 days a request would use up the day's reads after 200 summaries.
- Let the model count the problem runs too: names in 7 lists are easier to miscount than one level a day, and a gap in the stored days could pass unseen.
- Leave the claim of a trend to the model when days are missing: the rule is easy to check in code.
