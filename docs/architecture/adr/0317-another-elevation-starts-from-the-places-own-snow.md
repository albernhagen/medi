---
title: Snow at another elevation is the snow at the place's own, changed for the temperature
status: proposed; its split of most models' and ensemble members' water superseded by ADR-0330
date: 2026-12-31
---

# ADR-0317: Snow at another elevation is the snow at the place's own, changed for the temperature

Supersedes two rules of [ADR-0161](0161-derived-elevation-forecast.md): "The ratio comes from the moved temperature only", and NBM's and RRFS's snowfall being replaced by their water times that ratio. Its other rules stay: never fetch per elevation, only temperature moves with height, the 32°F to 38°F snow share, and how the answer says it is derived. [ADR-0109](0109-snow-depth-from-model-water-and-snow-ratio.md) and [ADR-0278](0278-fitted-fallback-snow-ratio.md) still decide the snow at the place's own elevation.

## Context

A higher elevation of the same place could show less snow than the lower one, with the same water and colder air (MEDI-815). At Red Mountain Pass, in the forecast recorded on 2026-12-29, the models averaged 9.3 in for January 2 at the pass (11,087 ft) and 8.5 in at 12,000 ft. There were two causes.

- **Two ratio rules.** At the pass an hour in a cold, wet block uses NBM's own ratio, 16 to 18 there. At another elevation every hour used only the fallback rule (Medi's own ratio from temperature and warm wind aloft), which stops at 15.
- **Lost snowfall.** NBM and RRFS send their own snowfall, sometimes with no water in the hour. Water times a ratio made that snow 0.

## Decision

Another elevation is worked out as a change from the answer at the place's own, never from scratch.

- **The ratio.** `ratio there = own ratio + fallback(temperature there) - fallback(own temperature)`, limited to 5 to 25. The own ratio is NBM's where it was used. Both fallback ratios use the models' median temperature and the same loss for warm wind aloft. With no temperature the ratio stays.
- **Most models.** Their snow water moves by the snow share and is multiplied by the new ratio, as before. Snow water a little over the hour's water is kept: Open-Meteo rounds the two apart.
- **NBM and RRFS.** Their own snowfall times `ratio there / own ratio`, times the share of the snow that stays snow. Rain that turns to snow is added at the new ratio. Their rain is the water their snowfall leaves at the own ratio, or the rain they send when that is more: Open-Meteo sends 0 rain for both even in warm hours with water and no snowfall. The result is at most 25 times the hour's water, or the snowfall they send when that is more: they can send 15 to 1 at 35°F, where the own ratio is 6, and the change in ratio alone would make that 38 to 1 at 21°F.
- **Snowfall with no water** in the hour, from NBM or RRFS, has no ratio to change. It stays as sent higher up and shrinks with the snow share lower down.
- **Missing values** are missing at every elevation or at none, so the same models count in each day's average.
- **Ensemble members** follow the same rules for their snow water: over the water is kept, and with no water it stays higher up and shrinks lower down.
- `snowRatioSource` keeps its three values. At another elevation it names where the ratio started, so `nbm` there comes with a ratio that is no longer NBM's own.

## Consequences

- With no change in temperature the answer is exactly the stored forecast. Going up, no model has less snow in any hour; going down, none has more. `elevation_snow_test.go` checks both in 500 ft steps from 6,000 ft below to 6,000 ft above.
- On the recorded forecast, January 2 averages 9.26 in at the pass and 9.68 in at 12,000 ft, and January 3 averages 3.87 in at both. Below 20°F the fallback curve is flat, so colder air alone adds nothing there.
- No new Open-Meteo calls, API fields or source values.
- A ratio can now pass 15 at another elevation, where NBM's own was higher.

## Alternatives considered

- **NBM's ratio unchanged at every elevation.** It never shows less snow higher up, but at a warm lower elevation it would give dry snow's depth to wet snow.
- **Never let the higher elevation show less than the place's own.** It hides the wrong number and leaves the ratio, the chances and the lower elevations wrong.
- **Extend the fallback curve below 20°F.** It changes snow at every place's own elevation, and the curve is a separate decision (ADR-0278).
