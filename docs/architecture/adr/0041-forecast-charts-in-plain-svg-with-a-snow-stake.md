---
title: Forecast charts in plain SVG, with a snow stake
status: proposed
date: 2026-12-25
---

# ADR-0041: Forecast charts in plain SVG, with a snow stake

Supersedes [ADR-0038](0038-forecast-charts-in-plain-svg.md).

## Context

ADR-0038 chose plain SVG with no chart library for the mock forecast screen, and said hover and tooltips don't exist. MEDI-80 rebuilds the screen in the look Andy chose on 2026-12-25 (`design.md`, The snow field). It adds a snow stake: a marker on one shared time axis that reads every model at the chosen hour, moved by a slider, the keyboard, mouse hover and press-drag on the charts. The new rows also need things a chart library would not give for free: solid snow under the lowest model, a striped pole marked every inch, and a slider thumb that sits exactly on the stake.

The build still can't add packages, and the ticket rules out a chart library.

## Decision

- Keep drawing every chart as plain SVG in React, with no chart library.
- Every row shares one x scale: hour divided by the number of hours, times the measured width. `chart-geometry.ts` keeps the scales and paths; `stake.ts` holds the stake rules (start hour, x scale, pointer to hour, slider placement, readings and rounding), all pure and unit tested.
- The field is one client component. It measures its chart column with `ResizeObserver` and draws at real pixels, so text never shrinks. The server render uses the 328 px phone column and already shows the start hour's readings.
- The stake is a real `<input type="range">`, one step per hour, with a label and `aria-valuetext` such as "Friday 11 PM", so arrow keys work with no extra code. The input is shifted left by half a thumb and widened by one thumb, so the thumb centre sits on the stake at every hour.
- Pointer events on the charts move the stake: hover with a mouse, and press-drag with a mouse, pen or finger. The charts set `touch-action: pan-y`, so vertical swipes still scroll the page.
- The stake line is drawn inside each chart, not as one line over the whole board, so on phones it never crosses the readings between the charts.
- Colours stay CSS variables in `globals.css`, with the dark values following `prefers-color-scheme`.

## Consequences

- Still no new dependency, and nothing loads from another site.
- Medi owns more drawing code (about 650 lines in `charts.tsx`). Chart rule changes in `design.md` remain code changes here.
- The pointer handlers and `ResizeObserver` only run in a browser. Unit tests cover the pure rules and the server render; a person or agent checks the interaction in a real browser.
