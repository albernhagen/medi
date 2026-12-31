---
title: Save every zone's avalanche forecast as issued, each morning, for good
status: proposed
date: 2026-12-31
---

# ADR-0246: Save every zone's avalanche forecast as issued, each morning, for good

## Context

Medi holds only the newest avalanche forecast of an area. Avalanche Canada publishes only the current one, so a day not saved is lost. Area history (MEDI-673) needs what each forecast said on each day, and a later prediction milestone will read the same fields (MEDI-674).

avalanche.org lists a center's forecasts for a range of dates (`/v2/public/products`), without their avalanche problems. The problems need one call for each forecast (`/v2/public/product/{id}`). Avalanche Canada returns every forecast in one answer.

## Decision

- **One more step in the `digest` command**, the last one, so it takes no time from the emails or the other steps. It has 3 minutes. Its failures are logged and never change the emails, the report or the exit code.
- **All zones, not only those near saved areas.** Records are shared by everyone and hold no user data, so an area added later has a history.
- **One new Firestore collection**, `avalancheForecasts/{country}_{center}_{zone}_{valid day}_{issue time}`. The issue time in the ID makes a later issue a new document. The adapter only creates documents, so an earlier issue can't be changed. Documents never expire. One zone's records for a season are one range of document IDs, so no index is needed.
- **A forecast shared by several zones is stored once for each zone**, so a reader needs no second lookup.
- **Values stay as the source gave them**, next to a danger level of 0 to 5 that is the same for both countries. Texts and links are sanitised as the live forecast's are.
- **The valid day** is the first day a forecast is for. Canada says which it is. avalanche.org gives only times: a forecast is for the next day when it starts at 15:00 or later, in the zone's time, and still holds at noon the next day. Else it is for the day it starts. In the map layer recorded in February 2026, every center that issues in the morning has its forecast expire by 08:00 the next day, and every center that issues late starts at 16:30 or later and expires 24 hours on. So a midday update of a morning forecast stays on its own day.
- **Every run saves; there is no run log.** A run lists each center's last 7 days and keeps the newest issue for each zone and day, for today and yesterday. Yesterday counts because many western centers issue after the last run, 07:30 in Denver. It asks for the problems of a forecast only when a record is missing.
- **At most 150 calls a run**, 0.3 seconds apart. A 403 or 429 ends the calls to that source for the run. Canada goes first: it is one call.
- **`-avalanche-samples`**, for `demo-` projects only, reads recorded answers built into the command. Compose uses it, so local stacks don't call the two sources for this step.

## Consequences

- About 30 calls a run when nothing is new (28 centers, the map layer, Canada), so about 270 a morning over 9 runs, plus one for each new forecast. The most possible is 1,350.
- About 220 small documents a day in midwinter, half of them Colorado's small areas, and about 4,000 Firestore reads a morning, of the free 50,000 a day.
- A US forecast whose problems can't be read is not stored until a later run reads them. If that never works by the next day's last run, the day is lost.
- An issue replaced by a later one before Medi's next run is never seen. A forecast edited without a new issue time keeps the first version Medi stored.
- A morning center that updates its forecast after 15:00 and also moves the expiry past noon the next day has that update stored under the next day. The times can't tell it from a new forecast.
- A center that always answers 403 would stop the centers after it in every run. The log names it.
- Avalanche Canada regroups its zones from day to day and gives each group a new ID. A history by place must match the area names in `zoneName`, or outlines, which are not saved.

## Options not taken

- A once-a-day run log like `measuredWaterRuns`: fewer calls, but later runs would miss forecasts issued during the morning.
- Storing a shared forecast once with a list of zones: smaller, but a zone's season would need an index.
- Overwriting the day's record with the newest issue: loses what people read that morning.
