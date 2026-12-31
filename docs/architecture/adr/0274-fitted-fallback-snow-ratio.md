---
title: Where NBM has no snow ratio, fit one to surface temperature and the temperature and wind 400 m up
status: proposed
date: 2026-12-31
---

# ADR-0274: Where NBM has no snow ratio, fit one to surface temperature and the temperature and wind 400 m up

## Context

Medi turns each model's water into snow with one ratio an hour ([ADR-0109](0109-snow-depth-from-model-water-and-snow-ratio.md)). NBM's own ratio comes first. Where it isn't usable (most of Canada, days 12 to 14, warm or nearly dry hours) the ratio came from a curve of surface temperature alone, taken from dry inland sites. A review found that curve too high at wet and warm sites. Veals et al. (2025) found that temperature and wind about 400 m above the ground predict the ratio better than anything at the surface.

## Decision

- **The rule:** `13.62 + 0.108 × S + 0.0256 × A − 0.0233 × (A − 10)² − 0.0081 × W`, limited to 5 to 25. `S` is the old curve's ratio for the models' median surface temperature, `A` the temperature in °F and `W` the wind in mph 400 m above the point. The squared term puts the highest ratio near 10°F aloft, where the lightest crystals grow.
- **Above 28°F at the ground,** `S` stays at its 28°F value and the ratio then falls by as much as the old curve does. NBM's blocks above 28°F mix rain into the water, so there is nothing clean to fit there. `A` is held between -10 and 30, the range in the fit.
- **The air above the point** comes from a third request beside the forecast's two ([ADR-0123](0123-eight-forecast-models-in-two-open-meteo-requests.md)): temperature and wind speed at 925, 850, 800, 750, 700 and 650 hPa from `gfs_global`, the model in the fit data. The two levels around 400 m above the point, at their standard-atmosphere heights, are joined by a straight line. Points under 362 m use 925 hPa, points over 3,191 m use 650 hPa; three of the inland points in the data are that high.
- **Cost:** 1.2 weighted calls for 14 days, which the shared count in Firestore rounds up to 2. It has its own cache entry and saved answer, and spends from the same budget as the forecast it belongs to.
- **When it fails** or the budget refuses it, the forecast is still sent and its ratios come from the old curve. A benchmark record made that way is stored as incomplete, so a later run that day replaces it. The source is `temperature` either way, so the API's shape doesn't change.
- **Everything that works out snow uses it:** the forecast page, the Areas page, the email, the chances, other elevations (with the air above that elevation), the benchmark records ([ADR-0237](0237-benchmark-site-forecasts.md), now three calls a site and 71 weighted calls) and the daily forecast records, which read the saved upper air and still never call Open-Meteo.

## The fit

- **Data:** `apps/api/internal/weather/testdata/snowratiofit/snowratiofit.json`, fetched by the MEDI-470 workflow on 2026-12-31: hourly NBM and GFS for 2026-10-31 to 2026-12-29 at 12 mountain points. Eight are in the fit. Four are held out: Stevens Pass and Mt Baker (maritime), Wolf Creek Pass and Big Sky (inland).
- **Target:** NBM's ratio in each 6-hour block where Medi would use it (at least 0.05 in of water, mean at most 28°F), 170 blocks in the fit and 66 held out.
- **Inputs:** the median of the NBM and GFS surface temperatures in the file, the closest it has to the models' median, and GFS's air 400 m up. The rule is worked out for each hour and averaged over the block.
- **Method:** ordinary least squares, one row a block. About 25 forms were compared by leaving out one fit point at a time. This form had the lowest error of those that use the surface curve (2.48; the old curve alone has 2.74). Two scored slightly lower, one with no surface temperature (2.41) and one with it as a straight line of almost no slope (2.46), but both would give hours with warm ground too much snow.
- **Check:** `snowratiofit_test.go` works the constants out again and checks the held-out points on every test run.

| Held-out points  | Blocks | Average against NBM's | Average error of a block | Old curve: average | Old curve: error |
| ---------------- | ------ | --------------------- | ------------------------ | ------------------ | ---------------- |
| Maritime         | 44     | -6.6%                 | 1.88                     | -1.6%              | 1.91             |
| Stevens Pass, WA | 21     | -5.0%                 | 1.63                     | -1.6%              | 1.75             |
| Mt Baker, WA     | 23     | -8.4%                 | 2.12                     | -1.6%              | 2.06             |
| Inland           | 22     | -1.7%                 | 2.41                     | -2.9%              | 2.68             |

**The held-out points were looked at twice.** The first version took the single nearest pressure level. Its maritime average was 16.0% below NBM's, outside the 15% limit, and its error 2.93. The nearest level was about 200 m above both held-out maritime points but about 600 m above the maritime points in the fit, so the input meant different things at each. Reading the air at exactly 400 m fixed that, and lowered the error on the fit points alone from 2.62 to 2.47. No other change was made after seeing held-out results, but they are no longer a fully independent check.

## Consequences

- The gain is clear at the maritime points the rule was fitted to (error 2.84 to 1.99, average from 15.1% above NBM's to 4.1%) and small at held-out ones. The old curve was not too high at Stevens Pass and Mt Baker, so the new rule reads lower than both NBM and the old curve there.
- The error of a single block is still about 2, or 15.2% of NBM's ratio on average at the held-out maritime points. "Within 15%" holds for the average ratio, not for each block.
- The data is 60 days of one early winter at 12 points. Snowslide Canyon has only 3 usable blocks. Midwinter cold, spring and Canada are not in it. Refit after a full season: run the workflow again, and the test prints the new constants.
- NBM's ratio is itself a forecast, not a measurement.
- A page view of a point not saved yet costs 10.3 weighted calls, not 9.1, and one more request in a row before it shows.

## Alternatives considered

- **The nearest pressure level only.** See above: its height over the ground varies by hundreds of meters.
- **700 hPa everywhere.** A higher error at the fit points (3.05); at Mt Baker it is 1,700 m above the ground.
- **A separate climate setting per place.** It needs a map of climates and a jump where they meet; the air above a point already differs between them.
- **Adding the levels to the eight-model request.** Open-Meteo charges variables times models, so it would cost 9.6 more.
- **A new ratio source value.** The web client reads an unknown value as missing, and the reader gains little from it.
