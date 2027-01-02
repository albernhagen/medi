# Snow, water and depth units

Every snow, water and snow depth value Medi shows carries its unit in one form (MEDI-424; `design.md`, Type). The API still sends inches; only the text changes.

## Product

- Inches are the double prime with no space: 35″, 0.5″. A range writes the mark once, after its higher end: 9–15″. Medi never writes " in" or a bare number for these values.
- This covers the forecast page (the "Right now" station sentence, storm headline, 14-day strip, chart tick labels, stake readings, chance rows, snow by model table and its totals, "How snow is worked out", nearby stations and their depth charts, season snowpack, forecast accuracy), the Areas page glance, and the daily email.
- On the web, screen readers hear the unit in words: "9 to 15 inches". There the visible text is hidden from them and visually hidden words stand in; in the email's overview table each snow cell has an accessible name in words. The email's per-area weather lines are plain text with the mark and no added words: wrapping every line would push a large digest past the mailers' 192 KB limit. Some mail apps may drop `role` and `aria-label` (not checked app by app); there the reader hears the visible text, which is unchanged.
- The email's plain-text part writes a straight double quote: 35". Its HTML part uses the double prime.
- The daily email follows the account's units ([daily-digest.md](daily-digest.md#inches-or-metric), MEDI-900). In metric it writes snow as 14 cm or 5–23 cm, gusts as 57 to 84 km/h and the overview's wind as 23 km/h, gusts 51 W at 2 PM, and a screen reader hears "5 to 23 centimetres".
- In inches, feet (elevation), mph and °F are unchanged. The Areas table's temperatures and wind come from the same formatter (MEDI-641), and so do the elevations written by `feetText`.
- On the web, the Areas page, the add-place sheet and the elevation editor ([areas-dashboard.md](areas-dashboard.md#inches-or-metric), MEDI-899) and an area's [Maps view](area-maps.md) (MEDI-811) are in metric for an account that uses it. The formatter writes centimetres with a space (89 cm, 23–38 cm) and millimetres for water (11 mm), rounded to one decimal under 1 and whole numbers above; whole °C (0°), km/h (16 km/h) and metres (3,358 m). A screen reader hears those units in words too: "3,358 metres", "51 kilometres an hour", "-6 degrees Celsius".
- Distances follow the account's units: "1.4 miles away" or, with metric, "2.3 km away".

### The forecast page in metric

Every view of the forecast page is in metric for an account that uses it (MEDI-898). An account on inches sees no change. When the units can't be read, the page loads in inches.

- **Numbers:** snow and depth in cm, water in mm, temperature in °C, wind in km/h, elevation in m, distance and visibility in km. An hour's water is in tenths of a millimetre ("1.3 mm"), because a whole one is too coarse for the sum beside it. A freezing level is to the nearest 50 m.
- **Chart scales:** picked as round metric numbers, not converted inch ones: 10, 20 cm or 50, 100 km/h. The data under them is the same. "Freezing, 0°C" names the freezing line. The stake's pole has a mark every 5 cm.
- **14 days:** the snow bar runs from 0 to 25 cm, and for a bigger day to the next 5 cm.
- **Chances:** the API's 1, 6 and 12 inch chances, called 2.5, 15 and 30 cm.
- **The elevation note:** the API sends it as text in feet ("Worked out from the forecast at 11,018 ft"); the page writes its heights in metres. The page's address keeps whole feet (`&elevation=12518`).
- **Phones:** in metric the 14 days and the snow by model table have their own column widths, so amounts such as "23–38 cm" fit 360 px. A range too long for its line puts "cm" under its numbers.
- **As they were sent:** what NWS, Environment Canada, the avalanche centers, the AI summary and Chris Tomer say. Medi's own limits also stay in inches, such as the 0.3 inches under which a day says "No snow".

## Architecture

- `apps/web/lib/units.ts` is the one web formatter. `length` and `lengthRange` take inches and options: the unit system (`imperial` or `metric`), the kind (`snow` or `water`) and the rounding each place already used (`people`: one decimal under 1, whole above; `tenths`; `hundredths`; `whole`). In a range, a lower end that rounds to zero is a plain 0: "0–0.1″". `UNIT_SYSTEM`, `imperial`, is the constant a call gets when it passes no system. A page that follows the account's choice passes the system in; the choice is never kept in a shared variable, where two people's requests would mix. `temperature`, `temperatureRange`, `speed`, `speedRange` and `elevation` take °F, mph and feet and write whole °F or °C, mph or km/h, and feet or metres. `spokenLengths` turns the written form into words for screen readers, "-6°C" included, and `spokenTemperature` does for a temperature with no letter. `measureIn` and `measureFrom` take a value to the reader's unit and back, for the chart scales.
- **Forecast page:** `app/forecast/page.tsx` reads `accountUnits` once per request and passes the units to the functions that write each view on the server. It also puts them in `AccountUnits`, where the charts and the other browser parts read them with `useUnits`. An action pressed on the page that words its answer on the server ("30 days", "Make default") gets the page's units from the browser, and `unitsFrom` takes anything but `metric` as inches.
- **Chart scales:** `roundDomain` (`chart-geometry.ts`), and `snowTop`, `snowTicks`, `depthDomain`, `temperatureScale` and `poleMarks` (`stake.ts`), pick round numbers in the reader's unit and give them back as the API's inches, °F, mph or feet, so a tick and the data share one scale.
- `apps/web/components/measure.tsx` (`Measure`) renders text that may hold a length: the visible text hidden from screen readers, and the spoken words visually hidden. `MeasureMetric` does so only for metric values, where inches are read as written.
- `apps/api/internal/digest/template.go`: `units` writes the email's snow cells, weather lines, wind and gusts in inches and mph or in centimetres and km/h. In metric it converts and rounds as `units.ts` does for snow. The plain-text template's `straight` function swaps the double prime for a straight quote, and the HTML template's `snow` block gives each overview cell `role="img"` with an `aria-label` in words (`spokenSnow`). Chart tick labels use `tickLabel`, which writes the number and the unit together, so an axis never pairs an inch number with a metric unit.
- Tests: `apps/web/lib/units.test.ts` (both systems), the forecast and Areas page tests (`forecast-metric.test.tsx` opens every view in metric, `metric-scales.test.tsx` checks the scales), `apps/web/e2e/forecast-metric.spec.ts` (every label fits in both units), and `apps/api/internal/digest/overview_test.go` and `units_test.go`.

One in, one out: no new screen, setting, store or endpoint. The formatter replaces the per-file inch helpers that wrote " in", and on the forecast page its own °F, mph, ft and mile text.
