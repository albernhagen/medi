# Mock forecast screen

`/forecast` shows a full forecast for Grand Mesa, Colorado, built from committed sample data (MEDI-54). It exists so Andy can review the approved look from `design.md` in the running app before real data is wired in. The real forecast screen in a later milestone replaces it.

## Product

- Open `http://localhost:3000/forecast` (`pnpm --filter web dev`). No link leads there; the home page still shows the latitude and longitude lookup.
- Sections, in the phone order from `design.md`: area name and a one-sentence summary, avalanche danger, snow by day, hourly charts (snow total, temperature, hourly snowfall water, wind and gusts), avalanche problems, the NWS key messages, sources, and a footer.
- The one-sentence summary is worked out from the models. Under it, an AI summary placeholder says it is a placeholder.
- The footer says "Sample data" and gives the forecast elevation, 2,744 ft. The sample was requested at that elevation, but the point is at about 10,536 ft, so its temperatures read too warm.
- At 1280 px and wider, snow and hourly charts sit in a 744 px main column and the avalanche sections in a 400 px side column. Narrower screens get one column.
- The dark palette follows the system theme.
- Check it at 360 px wide and on desktop.

### How missing data shows

- Open-Meteo pads a model past the end of its run with zeros. NAM reads 0 for temperature, wind and direction from hour 78. Those hours count as missing, never as zero: the model leaves the range shading, its snow total stops, and it has no total for a day with any missing hour.
- GraphCast and AIFS send no gusts (null). The gust line is the middle of the models that do.
- A day no model covers says "No data", not "No snow". A model chart with no values at all says "No data from any model."
- A value that is missing is left out of the low, middle and high. A line with a missing hour has a gap.

## Architecture

- `apps/web/app/forecast/sample-forecast.json`: the sample. It holds the first 120 hours (19 to 23 February 2026) of eight hourly fields for seven models from `apps/api/internal/weather/testdata/openmeteo_forecast_response.json`, the CAIC forecast from `apps/api/internal/avalanche/testdata/nac_forecast_response.json` (danger, problems, bottom line, times) and the key messages block of `nws_afd_response.json`. It also records the point (name, coordinates, 10,536 ft) and `asOf`, the moment the sample stands for.
- `forecast.ts` (domain, no React): missing-data rules, spread (low, median, high), snow by day, the summary sentence, danger rows, problems and key messages.
- `chart-geometry.ts`: scales, SVG paths and label placement.
- `sample.ts` turns the sample into what the page shows. Avalanche expiry is judged against `asOf`, not today, so the sample's danger colours show.
- `page.tsx` (server, static), `avalanche.tsx` (danger block and rose) and `charts.tsx` (client: measures the column and draws the charts in SVG). No chart library: see [ADR-0038](../architecture/adr/0038-forecast-charts-in-plain-svg.md).
- Barlow 400 and 600 are served by the app from `apps/web/app/fonts` through `next/font/local`, for every page. The page makes no requests to other sites; the source links are plain links.

### Refreshing the sample

The sample was cut with a one-off Node script: read the three responses, keep `time` plus `temperature_2m`, `snowfall`, `precipitation`, `rain`, `showers`, `wind_speed_10m`, `wind_gusts_10m` and `wind_direction_10m` for each model, slice each to 120 entries, and keep the key messages text between `.KEY MESSAGES...` and the next `&&`. Run `pnpm exec prettier --write` on the file after.
