# Design tokens

`apps/web/app/globals.css` holds the app's design tokens as CSS variables on `:root`. Components and charts read these variables and never raw colours or font sizes.

- Colour: light values on `:root`, dark values in the `prefers-color-scheme: dark` block, which applies unless `<html>` has `data-theme="light"`. A `:root[data-theme="dark"]` block repeats the dark values for a stored dark choice. The theme switch sets `data-theme` ([app shell](app-shell.md)).
- Colours used on the snow field and footer (`--on-field*`, `--on-footer*`, `--stake-ink`) and the logo plate (`--plate`, `--on-plate`), and the white behind an uploaded full logo (`--logo-mat`), are the same in both themes on purpose.
- Chart series: `--model-nbm`, `--model-ecmwf`, `--model-gem`, `--model-gfs`; danger ratings: `--danger-1` to `--danger-5`.
- Type scale: `--text-sm` through `--text-hero`. Spacing: `--space-1` to `--space-14`. Radius: `--radius`.
- `app/tokens.test.ts` fails if a hex colour, `rgb()` or a font size appears outside the token blocks or in the forecast and shell components, or if the two dark blocks differ.
