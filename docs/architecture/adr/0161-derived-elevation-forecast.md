---
title: Forecasts at other elevations are worked out from the stored forecast, never fetched
status: proposed; its ratio from the moved temperature only, and its NBM and RRFS snowfall from their water, superseded by ADR-0317; its split moving from the model's own superseded by ADR-0330, but for NBM and RRFS
date: 2026-12-30
---

# ADR-0161: Forecasts at other elevations are worked out from the stored forecast, never fetched

Adds to [ADR-0109](0109-snow-depth-from-model-water-and-snow-ratio.md) (snow from water and an hourly ratio) and [ADR-0067](0067-saved-areas-in-firestore.md) (saved areas). Their rules are unchanged at a place's own elevation.

## Context

A tourer cares about the pass and about the slope 1,500 ft above it (MEDI-348). Checked live on 2026-12-29, Open-Meteo's `elevation` parameter only shifts temperature, by a fixed 0.65°C per 100 m; water, snowfall, rain, wind and humidity come back the same. The saved-answer key includes the elevation, so a fetch per elevation would cost a full new set: about 9 forecast calls and 45 ensemble calls, against a free tier of 10,000 a day.

## Decision

- **Never fetch per elevation.** The forecast and chances routes take an optional `elevationFeet`. With it, the API reads the stored forecast (and ensembles) at the place's own elevation, or fetches that once, and works the other elevation out in `internal/weather`.
- **Only temperature moves with height.** Every model's temperature and the feels-like temperature shift by 0.65°C per 100 m, the rate Open-Meteo uses. Medi then reruns its own rain or snow split and snow ratio at the shifted temperature. Water, wind, gusts, cloud, humidity and freezing level are unchanged.
- **The split moves from the model's own.** Medi's snow share is 1 at 32°F or colder and 0 at 38°F or warmer, a straight line between. Going colder only turns rain to snow, and going warmer only snow to rain, in step with that share, so at the same temperature the model's split is kept. Ensemble members send no temperature, so their split moves with the forecast's median temperature at the other elevation.
- **The ratio comes from the moved temperature only.** NBM's 6-hour block ratio is for its own elevation, so a derived answer uses the temperature table for every hour. NBM's and RRFS's own snowfall is replaced by their moved snow water times that ratio, and the answer says so.
- **The answer says it is derived:** `derived: true`, `derivedFromElevation` and plain `notes`.
- **Areas hold 1 to 3 elevations** (`{label, feet}`), stored on the area document. The first is the place's own and can't be removed; the others must be 0 to 20,500 ft and within 6,000 ft of it.

## Consequences

- No new Open-Meteo calls, and no change to the daily budget or the saved answers.
- A derived answer is only as good as the lapse rate: inversions, cold pools and wind that differs with height are not shown. Wind or water by elevation needs pressure-level data, a later decision.
- The 32°F to 38°F ramp is Medi's own choice, not a model's; changing it changes every derived answer.
- A terrain correction fitted at a station's own elevation (MEDI-338) must not be applied as one for another elevation.
- Ski area base and top elevations are not held yet, so suggestions are the place's own and 1,500 ft up.
