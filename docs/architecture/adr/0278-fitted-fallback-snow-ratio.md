---
title: The fallback snow ratio also counts warm wind aloft, fitted to NBM's own ratio
status: proposed
date: 2026-12-31
---

# ADR-0278: The fallback snow ratio also counts warm wind aloft, fitted to NBM's own ratio

Extends [ADR-0109](0109-snow-depth-from-model-water-and-snow-ratio.md): its point 3, the ratio for an hour with no usable ratio from NBM (the US National Weather Service's blend of models). Its other rules stay.

## Context

Where NBM gives no snow ratio (most of Canada, days 12 to 14, warm or nearly dry blocks) Medi worked one out from the models' median surface temperature alone. That curve was fitted at dry inland sites and reads high at some wetter ones: at Schweitzer Basin, Idaho, it averages 14.1 where NBM says 10.7. Veals et al. (2025) found temperature and wind about 400 m above the ground predict the ratio better than anything at the surface.

## Data

`apps/api/internal/weather/testdata/snowratiofit/snowratiofit.json` ([how it was fetched](../../features/snow-ratio-fit-data.md)): hourly NBM and GFS values from Open-Meteo's archive of past forecasts at 12 mountain points, 2026-10-31 to 2026-12-29. Snowslide Canyon is at its corrected place (35.342, -111.651).

- A sample is a 6-hour block where NBM's own ratio is usable by ADR-0109's rule, with that ratio (5 to 25) as the target.
- Fit on 8 points, 170 blocks: Schweitzer Basin, Mt Hood, Palisades Tahoe, Snowslide Canyon, Red Mountain Pass, Berthoud Summit, Alta, Teton Pass.
- Held out, 66 blocks: Stevens Pass and Mt Baker (maritime), Wolf Creek Pass and Big Sky (inland).

## Decision

- **The rule.** `ratio = curve(surface temperature) - loss`, limited to 5 to 25, for each hour.
  - `curve` is ADR-0109's: 15 at 20°F or colder, 13 at 25°F, 9 at 30°F, 6 at 34°F or warmer, from the models' median temperature.
  - `loss = 0.0103 × wind aloft (mph) × warmth aloft (°F)`, at most 6.
  - Warmth aloft is how much warmer that air is than the surface temperature carried up to its height at Medi's standard lapse rate, 0.65°C per 100 m. It is 0 when the air is no warmer.
- **Where aloft is.** The pressure level nearest 400 m above the point, of 850, 800, 750, 700 and 650 hPa, by standard-atmosphere heights.
- **Method.** Least squares on the 170 blocks for one number, 0.0103. The surface temperature is the median of NBM's and GFS's. With GFS's alone, as where NBM has no data, the fit gives 0.0101.
- **The most it can lose is 6,** just over the largest loss of any block in the fit (5.9). Without it, a deep cold pool under warm wind, which the data has none of, would drop to 5.
- **One more request.** `gfs_global`, the model of the fit: temperature and wind speed at the five levels, for the forecast's days. It costs 1 weighted Open-Meteo call for 14 days and 1.14 for 16. It has its own cache entry and saved answer and spends from the same daily budget as the forecast beside it: the API's, the glance's quarter, the digest's or the benchmark's. It goes out at the same time as the conditions request.
- **Everyone uses it.** The page, the glance, the ensembles, the digest, the daily forecast records and the benchmark records work snow out from the same answer. The daily records read the saved upper air and still never call Open-Meteo.
- **When it fails** or lacks an hour, the loss is 0: ADR-0109's curve. A failed call is tried again after a minute:
  - The glance asks again, even when the page's forecast is in memory, so it shows the page's snow. It keeps that forecast and takes only the air aloft from its own request.
  - The benchmark stores the record as `complete: false`, so a later run that day replaces it. Those records are kept for good, so they must not mix the two rules.
  - The digest works its table out from the forecast its weather lines used, with or without the air aloft, so one email never shows both rules.
- **At another elevation** ([ADR-0161](0161-derived-elevation-forecast.md)) the loss is the one at the place's own. Both the surface temperature and the height to the level move at the same lapse rate, so the warmth aloft doesn't change.
- `snowRatioSource` stays `temperature` for these hours, so the API's shape doesn't change.

## Results

`snowratio_fit_test.go` runs the API's own functions on the data, fits the number again and fails when it or the checks below stop holding.

| Held-out points | Blocks | Mean ratio against NBM's | Mean error, new | Mean error, temperature only |
| --------------- | ------ | ------------------------ | --------------- | ---------------------------- |
| Stevens Pass    | 21     | 1.9% lower               | 1.75            | 1.75                         |
| Mt Baker        | 23     | 2.6% lower               | 2.03            | 2.06                         |
| Two inland ones | 22     | 3.0% lower               | 2.667           | 2.675                        |

- "Within 15% on average" is read as the mean ratio, the way the review compared points (14.0 against 8.9). A single block is off by 15.7% on average at the two maritime points (15.9% before): NBM's ratio varies more from block to block than any rule tried here explains.
- The held-out points had little warm wind, so the new rule and the old one are nearly the same there. They show it does no harm, not that it helps.
- What it gains shows when each fit point is left out in turn and the rule is fitted on the other seven. The mean error falls from 2.63 to 2.39. Schweitzer Basin goes from 32% too high to 7%, and Mt Hood from 15% to 7%. The other six stay within 4 points of where they were, and the fitted number stays between 0.0100 and 0.0104.

## Consequences

- A forecast costs 10.1 weighted calls instead of 9.1, so the API's 8,000 a day cover about 790 new points instead of 880. A glance costs 9 instead of 8, and a benchmark site 71 instead of 69 (4 sites 284, the most allowed, 6, 426 of its 450).
- Totals drop in windy, warm storms without NBM's ratio and stay the same in calm ones. The rule never raises a ratio, so it still gives at most 15.
- No block over 28°F was fitted, because rain makes NBM's ratio wrong there. For those hours the curve is as before and the loss is an extrapolation.
- 60 days of one early winter is a small sample. Fetching new data can fail the fit test; then fit again and supersede this ADR.
- A point under about 1,000 m reads air more than 400 m up, and one over about 3,200 m reads air closer. The lapse rate corrects for the height. The fit has points that high, but none that low.

## Alternatives considered

- **A straight line in surface temperature, temperature aloft and wind.** With each point left out in turn its mean error was 2.69 to 2.74, no better than the temperature curve's 2.63. It also needs the curve replaced for warm hours that the data can't check.
- **Temperature aloft without wind, or wind alone, on top of the curve.** 2.70 to 2.90 and 2.76 to 2.80.
- **Other lapse rates for the warmth aloft.** From 0.55 to 1.4°C per 100 m the error was 2.39 to 2.56, best near the 0.65 Medi already uses.
- **A maritime or inland switch.** It needs a climate map, and Palisades Tahoe is maritime but reads slightly low already.
- **Adding the ten variables to the forecast request.** Open-Meteo would charge them for all 8 models: 8 more calls instead of 1.
- **A new `snowRatioSource` value.** It would change the API and the page for a detail the page now says in words.
