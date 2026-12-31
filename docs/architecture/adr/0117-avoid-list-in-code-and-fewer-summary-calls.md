---
title: The avoid list is built in code from the center's forecast, and stored summaries last longer
status: proposed; its rule that the avoid list is never stored superseded by ADR-0254 for dated copies
date: 2026-12-29
---

# ADR-0117: The avoid list is built in code from the center's forecast, and stored summaries last longer

This replaces the minimum age and the share key's elevation in [ADR-0084](0084-shared-summaries-by-share-key.md) and [ADR-0074](0074-summary-input-bundle.md), and the avoid list in the answer Claude gives. The rest of both stands.

## Context

One avalanche problem on six aspects in two bands showed as twelve avoid lines with the same reason. Andy asked for one line per problem, and for saved summaries to be reused so tokens aren't wasted. Those lines were also most of Claude's answer, which had to be given more room the same day ([ADR-0108](0108-more-room-for-the-claude-answer.md)).

A saved area's summary was remade whenever its inputs changed and it was 3 hours old. The weather models change the inputs every few hours, so an area opened through the day could cost up to 8 calls with the same avalanche forecast. The share key also held the elevation. That comes from USGS or, when USGS is slow, from Open-Meteo, so one place could get two keys and two summaries. And after a failed call, every page view made another.

## Decision

- **Code builds the avoid list.** `ApplySafety` makes one item for each danger rating of Considerable or higher today, then one for each problem the center lists, with the center's likelihood and size as the reason. Claude is no longer asked for it. The list is worked out each time a summary is served and never stored.
- **Grouping keeps every aspect and band.** Bands with exactly the same aspects are joined. Bands that differ stay apart: "N to E, above treeline; NE, near treeline". A range is used only for 3 or 4 aspects in a row. Five or more read as "all aspects except SW and W", because "NW to S" could be read either way round the compass. A test runs all 256 sets of aspects and checks that none loses or gains an aspect and that no two read the same.
- **What Medi can't read is said.** A problem with missing, cut or unknown locations keeps the places Medi can read, and its reason sends the reader to the center's forecast.
- **Ride items are grouped too.** Claude gives lists of aspects and bands with one reason, at most 3 items asked for and 6 accepted. The safety check still works on each aspect and band. When it takes part of an item out, a fixed reason replaces Claude's, whose words may be about the part that is gone.
- **The email's "Where:" lines** use the same wording.
- **A stored summary lasts 6 hours** when its inputs change (`DefaultMinAge`), up from 3. It ends sooner when the center replaces its forecast, or when a new day starts in the area's time zone, since "today" would then be wrong.
- **The share key leaves the elevation out.** Its prefix is now `sk2-`, so summaries in the old shape are never read.
- **A failed call is remembered for 15 minutes** per share key, in memory, and no other call is made for that key in that time. A request that ended early, the daily cap and an unreadable call count are not remembered.

## Consequences

- An area opened all day costs at most a call every 6 hours, plus one for a new day and one for each new avalanche forecast.
- The weather in a summary can be up to 6 hours old. The avoid list, the safety check and the rest of the forecast page use the latest data.
- Claude can no longer add a slope to avoid that the center doesn't name, such as one with fresh wind loading. That belongs in the watch list.
- Two saved points within about 1 km and with different elevations share a summary. Its snow amounts are those of the point asked about first, since the snow ratio follows the temperature at the point's elevation ([ADR-0109](0109-snow-depth-from-model-water-and-snow-ratio.md)). The forecast page always uses the exact point.
- The first view of each area after the deploy makes one new summary. The old documents (`sk1-...`) stay in Firestore, a few kilobytes each, and nothing reads them. Rolling back reads them again.
- While only one of the API and the web app is on the new version, the summary section says it didn't load.
