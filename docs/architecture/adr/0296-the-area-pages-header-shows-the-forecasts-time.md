---
title: The area page's own header shows when the forecast is from, and the layout slot goes
status: proposed
date: 2026-12-31
---

# ADR-0296: The area page's own header shows when the forecast is from, and the layout slot goes

## Context

ADR-0051 put an area header in the top bar, filled by a second route tree, the root layout's `app/@area` slot. By MEDI-706 it held one line: "Forecast as of" and a time. The page's own header showed another time, when the page was loaded. Read together, a 6-hour-old forecast looked fresh. Andy asked on 2026-12-31 for one clear date and time (MEDI-756).

## Decision

- The page's header shows the weather forecast's time. The top bar shows none, so the `@area` slot, `AreaHeader` and the shell's `areaHeader` are removed. This replaces those parts of ADR-0051; the point still travels in the address.
- Every source's time on the page goes through one function and one component (`forecast/freshness.ts`, `freshness-line.tsx`). The server writes the date and time in the area's time zone; the browser works out the age and whether it is old.

## Consequences

- One route tree renders `/forecast`. The page and its title still share one API answer.
- A page kept open or cached never shows a wrong age. Without JavaScript there is no age and no "Old:".
- The browser never formats the time itself. Its time zone data can differ from the server's, as with British Columbia's 2026 change to one time all year, and then the two renders would disagree.
- Rejected: working out the age on the server. It is wrong as soon as the page is kept open.
- Rejected: keeping the slot and rendering nothing in it. It is five files that do nothing.
