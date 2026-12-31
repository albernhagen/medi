---
title: One history route over stored days, with each morning's avalanche zone outlines kept
status: proposed
date: 2026-12-31
---

# ADR-0290: One history route over stored days, with each morning's avalanche zone outlines kept

Adds to [ADR-0246](0246-save-avalanche-forecasts-each-night.md) (saving every zone's avalanche forecast each morning), whose outlines "are not saved", and to [ADR-0254](0254-dated-summaries.md) (one kept copy of the AI summary per share key and day).

## Context

Area history (epic MEDI-673) needs, for a point and up to a season of days, what Medi stored: avalanche forecasts, model forecasts, station readings and AI summaries. The route may call no avalanche center and no Open-Meteo (MEDI-683).

The avalanche records are stored by zone, so the route must know which zone held the point. The live forecast finds it by calling avalanche.org for its map, or Avalanche Canada for the point. That is a call the route may not make, and it gives today's zone only. Avalanche Canada regroups its zones and gives each group a new ID, and Colorado's map merges small areas into different groups from day to day. With today's zone, a past day in Canada would have no forecast, and one in Colorado could show the danger of a zone the point was not in.

## Decision

- **One route, `GET /history`,** with `latitude`, `longitude`, `from` and `to`, at most 250 days. It answers one entry a local day, each part null when nothing is stored, and figures for the range worked out from those days.
- **Each morning's zone outlines are stored,** by the digest step that stores the forecasts. It has avalanche.org's map already and makes one more call to Avalanche Canada.
- **They are cut into tiles of one degree,** `avalancheZoneTiles/{country}_{south}_{west}_{day}`. A point's season is then one small document a day, found by a range of document IDs, with no index. A test compares the tiles with the live lookup on the recorded US map.
- **A day with no zone map shows no avalanche forecast.** The nearest day's map could name the wrong zone.
- **A point in Canada is looked up in Canada's map first, then in avalanche.org's;** any other point only in avalanche.org's. The live forecast does the same.
- **Each kept summary marks its point's day,** `summaryPoints/{point}_{day}`, written in the same commit as the copy. A kept summary's own ID is a hash that covers the avalanche zone, so finding a point's summaries by it needs the zone of every day: a day with no zone map would look like one with no summary, and each zone would cost a query. The marker holds the share key, so that a later page can find the text.
- **Reads are ranges of document IDs, 20 days each, 8 at a time.** A season is 40 queries in the US and 53 in Canada for a point that stays in one zone. Forecasts are stored by zone, so a zone that gets a new ID every day needs one query a day instead: 277 and 290. Either way a day costs at most 5 document reads (two zone maps, a forecast, a weather record, a kept summary), more only when a center issued twice. A US season without summaries is about 750 reads, a Canadian one 1,000. `firestorerest.Client.Range` is the one helper for them.
- **A cap of 50,000 days read a UTC day in each API process,** which is 200 seasons, or about $0.15 of Firestore reads. The account rate limit alone would allow far more.
- **Firestore failing fails the answer; the station failing doesn't.** A missing Firestore read would look like a day with nothing stored. The station part has a status instead.

## Consequences

- About 200 more documents a morning, 125 for the US and the rest for Canada, a few KB each, and about 1,800 more reads, because each of the morning's 9 runs checks which are stored. Firestore's free limits are 20,000 writes and 50,000 reads a day.
- Danger history starts on the first morning the outlines are stored. Today's shows after the morning run.
- The Canadian forecasts filled in for earlier days ([ADR-0286](0286-canadian-avalanche-backfill.md)) stay stored but don't show, because those days have no zone map.
- A forecast that covers several days shows on the day it was issued for only. The ticket asks for the last forecast issued for each day, and a day without a new issue has none.
- One more small document for each new summary, at most 40 a day. `hasSummary` is false for the copies kept before this shipped: ADR-0254 merged on the same day, 2026-12-31.
- The first run decides the day's map. A center that regroups its zones later that morning is looked up by the earlier map.

## Options not taken

- Call the centers for the zone when the map is not in memory: breaks the rule against calls, and is wrong for past days.
- Ship one zone map with the code: Canada's IDs change from day to day.
- Store the zone of each saved area every morning: an area saved later would have no past, which ADR-0246 set out to avoid.
- Look for summaries by every share key the point could have had: misses days with no zone map, gives another answer for another range, and doubles the queries when zones change daily.
- One document a day with every outline: 0.4 MB a day to read, 100 MB for a season.
