---
title: Ask both ensemble requests for temperature, and draw its range on the temperature chart
status: proposed
date: 2026-12-31
---

# ADR-0341: Ask both ensemble requests for temperature, and draw its range on the temperature chart

Amends [ADR-0130](0130-five-ensembles-in-two-requests-for-14-days.md): the variables of its two requests and their cost. Its models, 14 days, merging and partial failure are unchanged.

## Context

The snow total and gust charts draw the spread of the ensembles (one model run many times with small changes; each run is a member). The temperature chart had only a line per single model. Andy asked for the same bands there (MEDI-854). Medi asked the ensembles for snowfall, precipitation and gusts, so no member had a temperature.

Open-Meteo counts variables × member columns / 10 for up to 14 days ([ADR-0115](0115-open-meteo-answers-and-daily-count-in-firestore.md)).

## Decision

- **`temperature_2m` on both requests, in °F.** GFS and ECMWF: 4 × 82 / 10 = 32.8 weighted calls. GEM and the two AI ensembles: 3 × 103 / 10 = 30.9. Together 63.7, against 45.2 before.
- **Percentiles per hour as for gusts:** the 10th, 25th, 50th, 75th and 90th across the members, for each ensemble and for all together, each ensemble weighted equally. An ensemble with no temperature is null and is left out of the combined ones; the page names those that send it.
- **Members' own temperatures.** They are not anchored to the parent model, as snow and water are ([ADR-0330](0330-ensemble-members-anchored-to-their-parent-model.md)), and no station fit changes them. Open-Meteo already moves them to the point's elevation.
- **Another elevation:** every percentile moves by the forecast's lapse, 0.65°C per 100 m ([ADR-0161](0161-derived-elevation-forecast.md)), from the same saved answers, with no new call.
- **Rain or snow stays split by the single models' median temperature,** so no snow number changes.
- **The benchmark job keeps its own list of variables,** without temperature. Its records hold none, and it has its own cap of 450 calls a day.

## Consequences

- With 6-hour reuse a point costs at most 4 fetches a day: 255 weighted calls, against 181. Six saved areas add at most about 450 a day to the cap of 8,000.
- The ensembles' share of 4,000 a day covers about 62 new points, against about 88. Past it the page shows the model lines alone.
- The answer grows by 6 hourly series, about 130 KB of JSON for 14 days by [ADR-0266](0266-adjusted-chance-bands.md)'s estimate.
- Saved answers from before have another key, so each point is fetched once more after the deploy.
- Not checked live: the build can't reach Open-Meteo. The client logs what Open-Meteo charges beside Medi's count (`open-meteo call cost`), which should read 32.8 and 30.9. If an AI ensemble sends no temperature, the page says so, and its 5.1 (ECMWF AI) or 3.1 (GFS AI) calls buy nothing.

## Alternatives considered

- **Temperature on the first request only** (GFS and ECMWF, as with gusts): 8.2 more a fetch instead of 18.5. "All together" would then mean two ensembles on this chart and five on the snow chart.
- **Split each member's water by its own temperature.** It changes the snow numbers, so it is a decision of its own.
- **Anchor the temperatures to the parent model.** The anchor corrects water lost to flattened mountains. The height shift already corrects temperature for that.
