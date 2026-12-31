---
title: Snow depth from each model's water and an hourly snow ratio, not Open-Meteo's fixed 7 to 1
status: proposed; its ratio for an hour with no usable NBM ratio extended by ADR-0278 (wind and temperature aloft); its snow water from Open-Meteo's snowfall over 7 superseded by ADR-0330
date: 2026-12-29
---

# ADR-0109: Snow depth from each model's water and an hourly snow ratio, not Open-Meteo's fixed 7 to 1

## Context

Open-Meteo's `snowfall` for GEM, ECMWF, GFS, AIFS and every ensemble is the model's snow water times a fixed 7 (0.7 cm per mm, in its docs). NBM alone sends its own snowfall with its own ratio. In cold mountain storms real ratios are often 12 to 20, so Medi's snow totals were about half what they should be: on the forecast page, the area list, the daily email, the AI summary and the chances of snow (MEDI-273).

At Red Mountain Pass (37.90, -107.71, 3392 m) for 2027-01-02, checked live on 2026-12-29:

| Model                | precipitation in | snowfall in |
| -------------------- | ---------------- | ----------- |
| gem_seamless         | 0.449            | 3.142       |
| ecmwf_ifs            | 0.579            | 4.051       |
| gfs_seamless         | 0.492            | 3.445       |
| ecmwf_aifs025_single | 0.51             | 3.56        |
| ncep_nbm_conus       | 0.543            | 9.071       |

Andy chose on 2026-12-29: use NBM's ratio for that period, else one from temperature.

## Decision

- One pure function set in `apps/api/internal/weather/snowratio.go` works out one ratio per hour for the point, and every weather path uses it. No new service, store or provider.
- For every model but NBM, `snow = snowfall / 7 × ratio`. `snowfall / 7` is the model's own snow water, so its rain stays rain. `precipitation` is never used as the snow water.
- The ratio:
  1. The answer's hours are split into blocks of 6 from its first hour.
  2. NBM's ratio for a block is its summed `snowfall` over its summed `precipitation`, used only when all 6 hours have both values and a temperature, the water is at least 0.05 in, and NBM's mean temperature is 28°F or lower. Warmer blocks mix rain into the water. It is limited to 5 to 25.
  3. Any other hour uses a ratio from the hour's median temperature across the models that have one, on straight lines between: 20°F or colder 15, 25°F 13, 30°F 9, 34°F or warmer 6. These are NBM's own medians over 70 days at six mountain sites.
  4. With no temperature for the hour, 12.
- NBM's own snowfall is never changed. A missing snowfall stays missing (ADR-0044); 0 stays 0.
- Cached Open-Meteo answers are shared and read-only: the mapping builds new snowfall columns and never writes to the cached ones.
- **Full forecast:** hourly snowfall and the day totals use the converted columns. `GET /weather/forecast` gains `hourly.snowRatio`, one number per hour. The page, the digest and the AI summary read these values, so they change with it.
- **Area list:** the small request ([ADR-0072](0072-area-glance-small-open-meteo-request.md)) also asks for `precipitation` and `temperature_2m`, so its ratios match the full forecast's and the dashboard keeps agreeing with the forecast page. Both requests start at the same local midnight, so the 6-hour blocks line up. This replaces ADR-0072's numbers: `RequestCost(4, 5, 2)` is 2 weighted calls, not 1, so 25 areas cost at most 50 an hour, not 25.
- **Ensembles:** each member's snowfall is converted before running totals, day totals and chances. The hourly ratios come from the point's full forecast through the weather service, which reads the shared forecast cache built in `cmd/api/app.go`. The page has always just asked for that forecast, so this normally costs nothing. Hours are matched by time, not by index; an ensemble hour the forecast lacks uses 12. If the forecast fails, the probabilities still answer with ratio 12 and a warning is logged. The forecast is asked for only after the ensemble answers.

## Consequences

- Snow totals in cold storms roughly double. In the Red Mountain block, NBM's ratio is 9.071 / 0.543 = 16.7, so ECMWF's 4.051 in becomes about 9.7 in.
- Warm storms can show less snow than before: above about 32°F the ratio is under 7.
- The forecast page and the probabilities can show different snow for the same model family: the ensembles' water differs from the deterministic models'. That was already true.
- The dashboard's small request costs 2 weighted calls. Worst case across users the 8,000 calls now last about 166 different points refreshed every hour of the day, not 333.
- A probabilities request for a point whose forecast is not cached makes a full forecast call (25 weighted calls). The forecast page asks for the forecast first, so this is rare. Such a client could use the half of the cap that ADR-0052 keeps for the forecast. That is accepted: only signed-in, invited users reach the route, within their request limit; the call fetches the same forecast `GET /weather/forecast` would, which the same user could ask for directly at the same cost; and its answer is cached for everyone. The total still stops at the daily cap. Using ratio 12 whenever the forecast isn't cached was rejected, because the same point would then show different chances depending on what someone opened first.
- The ratio uses temperatures at the model's 2 m level at the point's elevation, not the cloud level where snow forms. Terrain corrections to the water amounts are out of scope.

## Alternatives considered

- **Use `precipitation` as the snow water.** It counts rain too, so a mixed hour would turn rain into snow.
- **A fixed ratio of 12 or 15.** Simple, but wrong in warm storms and in very cold ones, and it ignores NBM, the one model with its own ratio.
- **Each model's own temperature for its own ratio.** Models would disagree on ratio as well as water, which makes the spread harder to read; one ratio per hour keeps the spread about the water.
