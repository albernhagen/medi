# Mock forecast screen

`/forecast` shows a full forecast for Grand Mesa, Colorado, built from committed sample data (MEDI-54, rebuilt in the new look by MEDI-80, full text and stake cards added by MEDI-83). It exists so Andy can review the look in `design.md` in the running app before real data is wired in. The real forecast screen in a later milestone replaces it.

## Product

- Open `http://localhost:3000/forecast` (`pnpm --filter web dev`), or use Forecast in the navigation. The page renders inside the app shell ([app shell](app-shell.md)); the home page still shows the latitude and longitude lookup.
- Sections, in the `design.md` order: area name, the one-sentence summary and avalanche danger; the snow field; the avalanche center quote and avalanche problems; the snow by model table; the full NWS discussion; and a footer with sources, the sample note and the Open-Meteo credit.
- The one-sentence summary is worked out from the models. Under it, an AI summary placeholder says it is a placeholder.
- The snow field is a full-width cobalt band, with white snow on it. Its rows share one time axis over five days: day ranges (lowest to highest model, and high and low temperature), the snow stake slider, snow total, temperature, water per hour and wind with gusts, then the day names.
- The snow total chart draws, in this order: range shading from the lowest to the highest model, solid snow under the lowest model, a dotted line for the middle of all seven models, the GFS, GEM, ECMWF and NBM lines, then the stake and a dot per model. Its scale is 0 to 10 in, and grows when a model goes higher.
- The snow stake reads every named model at one hour. The readings beside each chart show that hour: snow total, temperature, water per hour ("0.02 in snow, 0.01 in rain" when it is mixed) and wind with gusts ("gusts not given" when no model has them).
- Above 700 px, a card beside the stake on each chart names each model with its colour and value, highest first, so every dot has a key. It moves to the left of the stake when the right side has no room. At 700 px and narrower there is no card, because the same readings sit right above each chart.
- The forecast discussion shows every section the NWS office wrote, word for word: key messages, short term, long term, aviation, advisories and forecasters. Only the hard line wraps are joined. Text above the first heading shows as "Discussion". The parser was checked on live discussions from twelve offices on 2026-12-25: every word was kept, but small tables, such as Pendleton's point temperatures, run together as text. A small link goes to the original.
- The avalanche danger block also gives tomorrow's rating. The center's paragraph is shown in full, and so are its longer discussion and its notes on each problem when it sends them.
- CAIC sends neither a longer discussion nor problem notes through avalanche.org (checked on the live API on 2026-12-25). Its Regional Discussion is only on its own site, whose terms prohibit robots, data mining and reproduction without written permission, so Medi does not copy it.
- Move the stake with the labelled slider (arrow keys step one hour), by hovering the charts with a mouse, or by pressing and dragging on them with a mouse or finger. On touch, vertical swipes still scroll the page.
- The stake starts at the last hour of the day with the most snow: Friday 11 PM in the sample. The first render, before any JavaScript runs, already shows that hour's readings.
- Above 1000 px the top and the section below the field are two columns. At 700 px and narrower, each reading sits above its chart, with the four model readings side by side.
- The dark palette follows the system theme, unless the theme switch in the shell overrides it.
- Every value is rounded once, when it is shown. The snow by model table gives every model by day.

### How missing data shows

- Open-Meteo pads a model past the end of its run with zeros. NAM reads 0 for temperature, wind and direction from hour 78, early Sunday. Those hours count as missing, never as zero: the model leaves the range shading, its snow total stops, and it has no total for a day with any missing hour.
- A model with no value at the stake's hour shows a dash, which screen readers hear as "no data". The snow by model table shows a dash for a day the model's run did not cover.
- GraphCast and AIFS send no gusts (null). The gust line is the middle of the models that do.
- A day no model covers says "No data", not "No snow".
- A line or shading with a missing hour has a gap.

### Screen readers

- The slider has a label, "Snow stake hour", and announces the day and hour, such as "Friday 11 PM".
- Every reading is text, and the snow by model table is a real table. The drawings are hidden from screen readers.

## Architecture

- `apps/web/app/forecast/sample-forecast.json`: the sample. It holds the first 120 hours (19 to 23 February 2026) of eight hourly fields for seven models from `apps/api/internal/weather/testdata/openmeteo_forecast_response.json`, the CAIC forecast from `apps/api/internal/avalanche/testdata/nac_forecast_response.json` (danger, problems, bottom line, author, times, and the two discussion fields, which are null) and the whole `productText` of `nws_afd_response.json`. It also records the point (name, coordinates, 10,536 ft) and `asOf`, the moment the sample stands for.
- `forecast.ts` (domain, no React): missing-data rules, spread (low, median, high), snow by day, the summary sentence, danger rows, problems, the center's HTML as plain paragraphs and the sections of the NWS discussion.
- `stake.ts` (no React): the stake's start hour, the shared x scale, pointer position to hour, the slider placement that keeps its thumb on the stake, the readings at an hour, the day ranges and the snow by model table. Rounding happens here, once.
- `chart-geometry.ts`: scales, SVG paths and arrow spacing.
- `sample.ts` turns the sample into what the page shows. Avalanche expiry is judged against `asOf`, not today, so the sample's danger colours show.
- `page.tsx` (server, static), `avalanche.tsx` (danger block and rose) and `charts.tsx` (client: measures the chart column, draws the rows in SVG and moves the stake). No chart library: see [ADR-0041](../architecture/adr/0041-forecast-charts-in-plain-svg-with-a-snow-stake.md).
- Colours are CSS variables in `apps/web/app/globals.css`, with light and dark values. The home page lookup uses the same tokens and font.
- Sofia Sans and Sofia Sans Semi Condensed (variable, from `@fontsource-variable/*@5.3.1`, copied in, not installed) are served by the app from `apps/web/app/fonts` through `next/font/local`, for every page. The page makes no requests to other sites; the source links are plain links.

### Refreshing the sample

The sample was cut with a one-off Node script: read the three responses, keep `time` plus `temperature_2m`, `snowfall`, `precipitation`, `rain`, `showers`, `wind_speed_10m`, `wind_gusts_10m` and `wind_direction_10m` for each model, slice each to 120 entries, and keep the discussion's `productText` as it is. Run `pnpm exec prettier --write` on the file after.
