# Hourly charts: snowfall per 6 hours, feels-like, freezing level, gusts by model and sky

The forecast page's hourly section draws the charts Andy found missing against his notes and the Open-Meteo request (MEDI-303). Before this, snowfall was a running total only, wind and gusts showed only the middle of the models, and freezing level and cloud were not drawn. Plan: `docs/product/redesign.md`, the chart table under "Hour by hour". Web only: every value was already in the API's answer.

One in, one out: the snowfall per 6 hours chart replaces "Water per hour", and the gust lines by model replace the single middle gust line. Freezing level and sky are new charts with nothing to replace: they draw values the API already sent and the page dropped. The sky and snow depth start closed, so the page opens no longer than before.

## Weather row (MEDI-427)

Andy found the charts still did not say at a glance whether an hour snows, rains, is cloudy or clear. The weather row does, as one compact row at the top of the hourly charts, under the pinned day band and model key. It adds no Open-Meteo call or variable: every value it reads was already in the API's answer.

One in, one out: the row is new and always open, with nothing to replace; at 24 px tall it barely lengthens the page.

- One cell per 3 hours from local midnight, with a small plain SVG symbol drawn in the field's text colour. When 3 hours is narrower than 12 px (7 or 14 days on a phone, 14 days on a laptop), a cell covers 6, 12 or 24 hours instead, so symbols never overlap. A first or last cell cut short because the forecast starts or ends mid-cell joins its neighbour when it is narrower than 12 px. The row has the same night columns, midnight lines, current-hour line and stake line as the charts.
- The condition, worst first: Thunder when Open-Meteo's weather code (the point's best match) has a thunderstorm in any hour; Rain and snow when the cell has a snowy hour and a rainy hour; Light snow, Snow or Heavy snow when it has a snowy hour; Rain when it has a rainy hour; Fog when more than half the hours with a value have a fog code or visibility under 1 km; else Clear, Partly cloudy or Cloudy from the cloudiest level, averaged, in eighths of the sky (0 to 2, 3 to 5, 6 to 8).
- A snowy hour is the storm headline's: more than half of the models in consensus with a value have 0.05 in or more. The strength is the highest middle (median) snowfall of those hours: under 0.25 in an hour is light, 1 in or more is heavy. A rainy hour is one where the middle of the models in consensus has 0.01 in of rain or more. Hiding a model's line does not change the row.
- Night cells (the cell's middle in a night column) show the moon for Clear and Partly cloudy.
- Each cell's accessible name is its day, hours and condition: "Fri 3 AM to 6 AM: Light snow". A 24-hour cell names both days: "Fri 12 AM to Sat 12 AM: Snow". A cell with nothing to go on has no symbol and reads "No data", never Clear.
- The reading at the stake is the condition in words and "Chance of precipitation 80%" when the page has it.

## Product

The groups, in order. Each has the night columns, a line at each midnight, the current-hour line and the stake line, and its reading at the stake as text, which is the chart's text alternative (the drawings are hidden from screen readers).

1. **Snow total:** unchanged, except the solid white block under "Every model has at least this much" is now a thin line at the lowest model.
2. **Snowfall per 6 hours (new):** for each 6-hour block from local midnight, a pale bar to the highest model and a bright bar to the lowest, from the models in consensus. The reading at the stake: the range, "1.5–3.0″", then "Water in it: about 0.20″, at 12 to 1" from the models' average snow water and the API's snow ratio for those hours, then "rain up to 0.05″" when a model has rain in the block. A model with a missing hour in a block is left out of that block. Past day 7 (MEDI-342) the chart draws no bars and reads no model snow, water or rain, and says so: forecast skill is too low for a single model's snowfall.
3. **Temperature:** feels-like as one dotted line, and "Dotted line: feels like 16°" in the reading. Feels-like is the point's own value, from Open-Meteo's best match, not a model's.
4. **Freezing level (new):** a line for each model that sends it (GFS, ICON and RRFS today), and a dashed line at the point's elevation labelled "This point, 11,122 ft". The header note: "Above the dashed line, rain can reach this point". Past the models' last hour the reading says "Past these models' range"; when no model sends it, the reading says so.
5. **Wind gusts:** a gust line for each model that sends gusts, the wind speed as one thick line from the middle of the models, and the direction in words at the stake. A note names the models with no gusts ("AIFS and AIGFS send no gusts, so they have no line."). The arrows row stays; they point the way the wind blows, and the reading says so.
6. **Sky (new, closed at first):** three rows of cells for cloud at high, middle and low levels, one cell per 3 hours, brighter for more cloud. The reading: Mostly clear, Partly cloudy, Mostly cloudy or Overcast, from the cloudiest level in eighths of the sky (0 to 2, 3 to 5, 6 to 7, 8); then chance of precipitation, humidity and visibility in miles.
7. **Snow depth:** unchanged, now after the sky and closed at first.

- A model with no value for a field is left out of that chart and its reading, never drawn as 0. An hour with no cloud value gets no cell.
- A large readout that is zero, such as "0.0″" or "0 mph", is drawn at the normal reading size.
- At 360 px no chart is wider than the plot, in light or dark (the field is the same dark band in both).

## Architecture

- `apps/web/lib/medi-api-client.ts` now keeps the conditions' `relativeHumidity`, `precipitationProbability`, `cloudCoverLow`, `cloudCoverMid`, `cloudCoverHigh` and `visibility` (feet) beside the weather code and feels-like. Each is optional: a bad series is dropped on its own and never fails the forecast. The type is `ApiConditions` in `forecast.ts`.
- `apps/web/app/forecast/forecast.ts`: `HourlyForecast` gains `feelsLike`, `cloudLow`, `cloudMid`, `cloudHigh`, `precipChance`, `humidity` and `visibility`, one per hour, null when the API sent none. `firstHours` cuts them with the rest.
- `apps/web/app/forecast/hourly-charts.ts` (no React) holds the new rules: the 6-hour and 3-hour blocks, each block's snow by model, range, water, ratio and rain, the models that have freezing level or gusts, the no-gust note, the sky word, cells and text line, visibility in miles, and whether a readout is zero.
- `apps/web/app/forecast/stake.ts`: `readingsAt` adds `snowfall`, `temperature.feelsLike`, `freezing`, `wind.gusts` and `sky`, and drops the water per hour reading. `wind.gust` is now the lowest to highest model gust at the hour.
- `apps/web/app/forecast/hour-by-hour.ts`: the group ids in page order, `DEFAULT_CLOSED` (sky and depth), and a second key, `medi.openedCharts`, for the closed-at-first groups the reader opened, so a closed list saved before this still reads and a new chart starts as its default says.
- `apps/web/app/forecast/charts.tsx` draws `SnowfallChart`, `FreezingChart`, the new `WindChart` and `SkyChart`. `SnowField` takes the point's `elevation`, passed by `forecast-screen.tsx` from `view.ts`.
- `apps/web/app/globals.css`: `.floor`, `.feels-like`, `.bar-high`, `.bar-low`, `.sky-cell` and `.large-reading.zero`; the water chart's bar, hatch and key rules are gone.
- MEDI-427: `apps/web/app/forecast/weather-row.ts` (no React) holds the weather row's rules: the cell size, each cell's condition and night, its accessible name and the reading at the stake. It reuses `isSnowyHour` from `storm.ts` unchanged. `HourlyForecast` gains `weatherCode`, the point's WMO code per hour, cut by `firstHours` with the rest. `charts.tsx` draws `WeatherRow` and its symbols; `globals.css` adds `.weather-fill`, `.weather-line` and `.weather-cut`. Tests: `weather-row.test.ts` and `weather-row-page.test.tsx`.
- Tests: `hourly-charts.test.ts` (the rules), `added-charts-page.test.tsx` (each chart drawn from the sample), and the existing page tests for the new order and closed groups. `sample.ts` adds made-up sky values and a GFS freezing level, since the recorded sample has none.
