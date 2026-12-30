# Snow, water and depth units

Every snow, water and snow depth value Medi shows carries its unit in one form (MEDI-424; `design.md`, Type). The API still sends inches; only the text changes.

## Product

- Inches are the double prime with no space: 35″, 0.5″. A range writes the mark once, after its higher end: 9–15″. Medi never writes " in" or a bare number for these values.
- This covers the forecast page (storm headline, 14-day strip, chart tick labels, stake readings, model key chips, chance rows, snow by model table, "How snow is worked out", measured snow depth, forecast accuracy), the Areas page glance, and the daily email.
- Screen readers hear the unit in words: "9 to 15 inches". On the web the visible text is hidden from them and visually hidden words stand in; in the email's overview table each snow cell has an accessible name in words.
- The email's plain-text part writes a straight double quote: 35". Its HTML part uses the double prime.
- Feet (elevation), mph and °F are unchanged.
- Metric is ready in the formatter but not offered yet: centimetres with a space (89 cm, 23–38 cm) and millimetres for water (11 mm), rounded to one decimal under 1 and whole numbers above.

## Architecture

- `apps/web/lib/units.ts` is the one web formatter. `length` and `lengthRange` take inches and options: the unit system (`imperial` or `metric`), the kind (`snow` or `water`) and the rounding each place already used (`people`: one decimal under 1, whole above; `tenths`; `hundredths`; `whole`). `UNIT_SYSTEM` is the one place the system is set, `imperial` today, so a per-account setting can replace it without touching each call. `spokenLengths` turns the written form into words for screen readers.
- `apps/web/components/measure.tsx` (`Measure`) renders text that may hold a length: the visible text hidden from screen readers, and the spoken words visually hidden.
- `apps/api/internal/digest/template.go`: `inchRange` writes the email's snow cells and weather lines with the mark; the plain-text template's `straight` function swaps it for a straight quote, and the HTML template's `snow` block gives each overview cell `role="img"` with an `aria-label` in words.
- Tests: `apps/web/lib/units.test.ts` (both systems), the forecast and Areas page tests, and `apps/api/internal/digest/overview_test.go`.

One in, one out: no new screen, setting, store or endpoint. The formatter replaces the per-file inch helpers that wrote " in".
