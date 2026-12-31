---
title: Snow at another elevation is worked out as a change from the place's own snow
status: proposed
date: 2026-12-31
---

# ADR-0312: Snow at another elevation is worked out as a change from the place's own snow

This replaces one rule of [ADR-0161](0161-derived-elevation-forecast.md) (forecasts at other elevations come from the stored forecast): "The ratio comes from the moved temperature only". Its other rules stay: no Open-Meteo call for another elevation, only temperature moves with height, and the rain or snow split moves from the model's own.

## Context

A higher elevation could show less snow than the place itself, with the same water and colder air (MEDI-815). At Red Mountain Pass, the average of the models for January 2 was 9.2 in at 11,087 ft and 8.5 in at 12,000 ft. There were two causes:

- **Two ratio rules.** At the place, a cold, wet hour uses the snow ratio (inches of snow per inch of water) of NBM, the US National Weather Service's blend of models, here 16 to 18. At any other elevation every hour used the fallback rule, which stops at 15 and drops by up to 6 for warm wind ([ADR-0278](0278-fitted-fallback-snow-ratio.md)).
- **NBM's and RRFS's own snowfall was dropped.** It was replaced by their water times that ratio, so snowfall sent with little or no water disappeared.

## Decision

Start from the place's own answer and change it only by what the temperature changes.

- **Ratio.** An hour's ratio at the new elevation is its ratio at the place, whichever rule gave it, plus the fallback rule's ratio at the moved temperature, minus the fallback rule's ratio at the place's temperature. Both use the same loss for warm wind. The result is limited to 5 to 25. `snowRatioSource` keeps the source of the ratio it started from.
- **Models that send only water.** Snow is their moved snow water times the new ratio, as before.
- **NBM and RRFS.** Their snowfall is the one they send, times the change in ratio, times the share of the snow that stays snow. Rain that turns to snow is added at the hour's new ratio.
- **Snowfall with no water** stays as sent at a higher elevation. At a lower one it shrinks like any other snowfall.
- **Missing values** are missing at every elevation or at none, so the same models count in each day's average.
- **Snow water over the water.** Open-Meteo rounds the two apart, so a light hour can have slightly more snow water than water. That snow is kept. The ensemble members follow the same rule.

So a shift of 0 gives the stored forecast, and in any hour a higher elevation never has less snow from a model than a lower one.

## Results

Red Mountain Pass in Open-Meteo's archive of past forecasts (`snowratiofit.json`, the data ADR-0278 was fitted on), NBM's snowfall:

| Day         | At 11,087 ft | At 12,000 ft before | At 12,000 ft now |
| ----------- | ------------ | ------------------- | ---------------- |
| November 23 | 4.13 in      | 3.53 in             | 4.34 in          |
| December 2  | 6.06 in      | 5.34 in             | 6.93 in          |
| December 21 | 0.16 in      | 0.00 in             | 0.16 in          |
| December 22 | 4.25 in      | 3.53 in             | 4.25 in          |

`elevation_test.go` checks every model and hour in 500 ft steps, from 6,000 ft below the place to 6,000 ft above it. It uses this archive, a recorded eight-model answer and a day of odd values.

## Consequences

- In air colder than 20°F the fallback rule is flat, so a higher elevation shows the same snow as the place, not more.
- NBM's ratio is for the place's elevation. Using it as the start elsewhere takes the change with height from the fallback rule, which was not fitted across heights.
- A higher elevation can no longer show less snow because of real effects, such as wind stripping a ridge. The models can't tell those apart either.

## Alternatives considered

- **Use the fallback rule at both elevations.** It would change the snow at the place itself, and lose NBM's better ratio there.
- **Show the larger of the old answer and the place's own.** It hides the drop but not the wrong ratio, and it does nothing for lower elevations.
- **Scale NBM's and RRFS's snowfall by the whole change in snow share.** An hour that was all rain has no snow to scale, and one that was 1% snow would get 100 times its snowfall.
