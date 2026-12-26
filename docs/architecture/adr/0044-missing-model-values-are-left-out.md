---
title: Missing weather model values are left out, not zero
status: proposed
date: 2026-12-25
---

# ADR-0044: Missing weather model values are left out, not zero

## Context

The API asks Open-Meteo for 7 weather models at once. A model sends `null` for a time it has no value: past its forecast length (NAM stops after about 78 hours), outside its area (the US-only models in Canada), or for a variable it doesn't produce. Most value columns in the Open-Meteo response type were `[]float64` or `[]int`, and Go decodes `null` there as 0. The weather service then reported 0°F, 0 mph wind and 0 in of snow as if they were forecasts. A model with no column at all made the mapping panic on an index out of range.

## Decision

- Every hourly and daily value column in `openmeteo.ForecastAPIResponse` is a slice of pointers (`[]*float64`, `[]*int`, `[]*string`). `nil` means Open-Meteo sent no value.
- The weather domain keeps the existing `ModelValues[T]` map. A model with no value for a time has no key in that time's map. A missing value is never stored as 0 or -1.
- An absent column, or one shorter than the time list, counts as missing at every index it doesn't cover.
- Daily highs, lows and totals use only the hours a model has. A day with no hours for a model has no value for it. A day with only some hours is marked in `DailyForecast.PartialDay`, because a total over part of a day is too low to show as the day's.
- Wind needs both speed and direction. Missing gusts stay -1 in `types.Wind`, as before this change; the forecast route turns that into a missing value.
- Liquid precipitation is rain plus showers. A model that never sends one of the two uses the other alone. A model that sends both but lacks one for a time has no value for that time.
- The snapshot tool saves the raw Open-Meteo body, so fixtures keep the nulls.

## Consequences

- Code that reads `ModelValues` must check presence (`GetForModel`, `HasModel` or the map's `ok`), not assume all 7 models are there. When `ModelValues` is serialized to JSON for the web app, a missing model is an absent key.
- Fields that were commented out as "No data" in the mapping are now mapped for every model; they drop out on their own when Open-Meteo sends nulls.
- The committed fixture was saved from the decoded struct before this change, so it held zeros where GEM, NBM and NAM had run out. Those zeros are now nulls, worked out from the last hour each model had a temperature or wind. A refresh from the live API should replace it.
- Anything that shows a daily total must check `PartialDay` first.
