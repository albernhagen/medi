---
title: Adjusted water and snow beside the raw values in the forecast answer
status: proposed
date: 2026-12-30
---

# ADR-0183: Adjusted water and snow beside the raw values in the forecast answer

## Context

Forecast scores ([ADR-0160](0160-forecast-scores.md)) show how far each model's water has been from the water a nearby station measured. MEDI-357 asks the forecast API to use a stored factor per model to return a corrected hourly water and snow next to the raw ones, so the web page can later show a corrected total. Working the factor out and storing it (the station fit) is a separate ticket; no store exists yet.

## Decision

- **A port in the weather domain.** `internal/weather` owns `StationFits`: `StationFit(latitude, longitude)` returns the fit stored for a point, if any: the station's name, the fit window (first and last day, `YYYY-MM-DD`) and a factor per model, keyed by the forecast's model IDs (`GfsSeamless` and the others). The port reads storage only. It must make no Open-Meteo or station call, so the forecast route still costs one forecast call.
- **The rules are one pure function**, `weather.AdjustWater`. For each model with water and a factor: adjusted water is raw water times the factor; adjusted snow is the hour's snow water times the factor times the hour's snow ratio, the same ratio as `hourly.snowRatio` ([ADR-0109](0109-snow-depth-from-model-water-and-snow-ratio.md)). Only snow water makes snow, so a rain hour adds no adjusted snow. For every model but NBM and RRFS this equals raw snowfall times the factor.
- **A factor is used only when it is above 0 and at most 10.** Anything else, including not a number, counts as no factor for that model, so a bad stored record can't multiply a forecast wildly.
- **The answer always says why.** `adjustment.status` is `adjusted`, `no_fit` (nothing stored for the point), `no_factor` (a fit, but no usable factor for any model) or `unavailable` (the store failed, or the fit has no station name or a bad window). Each status but a full `adjusted` carries a `reason` sentence, and `modelsWithoutFactor` lists models left out. A failed read is logged and never fails the forecast.
- **Contract shape.** Each hourly model gains `adjustmentFactor`, `adjustedPrecipitation` and `adjustedSnowfall`, all three or none, rounded to a thousandth of an inch. The raw arrays, the snow ratio and the daily totals do not change.
- **Until the fit store lands, the API uses `weather.NoStationFits`**, which has no fit: every answer says `no_fit`. The ticket that stores fits adds an adapter behind the port and wires it in `cmd/api/app.go`.
- **The web client reads the new fields but nothing shows them yet.** A bad adjustment or adjusted series is dropped on its own and never fails the forecast.

## Consequences

- Adds one port and no route, page, setting or store.
- The fit store must key factors by the forecast's model IDs, not Open-Meteo's suffixes (`gfs_seamless`), and must find a fit by the forecast point's coordinates.
- Daily adjusted totals are not returned; the page can add up the hourly values when it shows them.
