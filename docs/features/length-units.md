# Snow, water and depth units

Every snow, water and snow depth value Medi shows carries its unit in one form (MEDI-424; `design.md`, Type). The API still sends inches; only the text changes.

## Product

- Inches are the double prime with no space: 35″, 0.5″. A range writes the mark once, after its higher end: 9–15″. Medi never writes " in" or a bare number for these values.
- This covers the forecast page (the "Right now" station sentence, storm headline, 14-day strip, chart tick labels, stake readings, chance rows, snow by model table and its totals, "How snow is worked out", nearby stations and their depth charts, season snowpack, forecast accuracy), the Areas page glance, and the daily email.
- On the web, screen readers hear the unit in words: "9 to 15 inches". There the visible text is hidden from them and visually hidden words stand in; in the email's overview table each snow cell has an accessible name in words. The email's per-area weather lines are plain text with the mark and no added words: wrapping every line would push a large digest past the mailers' 192 KB limit. Some mail apps may drop `role` and `aria-label` (not checked app by app); there the reader hears the visible text, which is unchanged.
- The email's plain-text part writes a straight double quote: 35". Its HTML part uses the double prime.
- The daily email follows the account's units ([daily-digest.md](daily-digest.md#inches-or-metric), MEDI-900). In metric it writes snow as 14 cm or 5–23 cm, gusts as 57 to 84 km/h and the overview's wind as 23 km/h, gusts 51 W at 2 PM, and a screen reader hears "5 to 23 centimetres".
- Feet (elevation), mph and °F are unchanged. The Areas table's temperatures and wind come from the same formatter (MEDI-641), and so do the elevations written by `feetText`.
- On the web, metric is ready in the formatter but not offered yet: centimetres with a space (89 cm, 23–38 cm) and millimetres for water (11 mm), rounded to one decimal under 1 and whole numbers above; whole °C (0°), km/h (16 km/h) and metres (3,358 m). Each account's choice is stored ([unit-choice.md](unit-choice.md)), but no page reads it yet.
- The recent avalanches' distances (MEDI-693) come from the same formatter, in miles or, with metric, kilometres. Other distances are in miles only.
- What a metric switch still needs on the web beyond the formatter: each page has to pass the account's units in; some elevations and winds are still written outside the formatter; chart scales are picked as round inch values, so in metric their tick labels convert correctly (10 in reads 25 cm) but are not round numbers; the 14-day strip's bar is a fixed 0 to 10 inch scale; and the chance thresholds are 1, 6 and 12 inches. A metric setting should give each of these round metric values.

## Architecture

- `apps/web/lib/units.ts` is the one web formatter. `length` and `lengthRange` take inches and options: the unit system (`imperial` or `metric`), the kind (`snow` or `water`) and the rounding each place already used (`people`: one decimal under 1, whole above; `tenths`; `hundredths`; `whole`). In a range, a lower end that rounds to zero is a plain 0: "0–0.1″". `UNIT_SYSTEM`, `imperial`, is the constant a call gets when it passes no system. A page that follows the account's choice passes the system in; the choice is never kept in a shared variable, where two people's requests would mix. `temperature`, `temperatureRange`, `speed`, `speedRange` and `elevation` take °F, mph and feet and write whole °F or °C, mph or km/h, and feet or metres. `spokenLengths` turns the written form into words for screen readers.
- `apps/web/components/measure.tsx` (`Measure`) renders text that may hold a length: the visible text hidden from screen readers, and the spoken words visually hidden.
- `apps/api/internal/digest/template.go`: `units` writes the email's snow cells, weather lines, wind and gusts in inches and mph or in centimetres and km/h. In metric it converts and rounds as `units.ts` does for snow. The plain-text template's `straight` function swaps the double prime for a straight quote, and the HTML template's `snow` block gives each overview cell `role="img"` with an `aria-label` in words (`spokenSnow`). Chart tick labels use `tickLabel`, which writes the number and the unit together, so an axis never pairs an inch number with a metric unit.
- Tests: `apps/web/lib/units.test.ts` (both systems), the forecast and Areas page tests, and `apps/api/internal/digest/overview_test.go` and `units_test.go`.

One in, one out: no new screen, setting, store or endpoint. The formatter replaces the per-file inch helpers that wrote " in".
