---
title: Forecast charts drawn in plain SVG, no chart library
status: superseded by ADR-0041
date: 2026-12-24
---

# ADR-0038: Forecast charts drawn in plain SVG, no chart library

## Context

MEDI-54 builds the mock forecast screen at `/forecast`. The ticket asked for one small React chart library, with plain SVG only for a chart the library can't draw. `design.md` (Charts) sets rules most libraries don't cover out of the box:

- Snow by day: a rounded range bar per day with one 10 px dot per named model at a fixed position.
- End-of-line labels with the model name and value, moved apart vertically when they would overlap, with a 1 px connector.
- Rain bars hatched at 45 degrees, 4 px apart, stacked on solid snow bars.
- Wind arrows every 3 hours above the wind panel.
- Text never under 13 px, at every width, with no sideways scrolling.

The build sandbox can't add packages (`package.json` and the lockfile are read-only), so the build could either stop and ask for a library or draw the charts itself.

## Decision

- Draw every chart as plain SVG in React, with no chart library.
- Pure helpers in `apps/web/app/forecast/chart-geometry.ts` hold the scales, paths, label spreading and tick rules, with unit tests.
- Hourly charts are a client component that measures its column with `ResizeObserver` and draws at that pixel width, so text stays at 13 px instead of shrinking with a `viewBox`. The server render uses the 328 px phone column.
- Colours come from CSS variables in `globals.css`, so the dark palette follows `prefers-color-scheme` with no JavaScript.

## Consequences

- No new dependency, and nothing ships to the browser beyond the page's own code.
- Tooltips, hover and zoom don't exist. A later ticket can add a library if the real forecast screen needs them; this ADR would then be superseded.
- Medi owns the drawing code (about 400 lines). Changes to the chart rules in `design.md` are code changes here.
