---
title: The Areas map is MapLibre GL over OpenFreeMap, tied to the table in the browser, with a server-rendered page for browsers without JavaScript
status: proposed
date: 2026-12-30
---

# ADR-0203: The Areas map is MapLibre GL over OpenFreeMap, tied to the table in the browser

## Context

The Areas page map loads MapLibre GL JS (BSD licence) and OpenFreeMap's tiles since MEDI-516. ADR-0169 and ADR-0180 decide which hosts the browser may load from, but no ADR records the choice of library and style. MEDI-322 puts the map beside the comparison table, labels each saved area's pin with its 7-day snow range, and links pins and rows. It also asks for a table that works without JavaScript. The Areas page can't do that today: everything after its loading page is streamed and put in place by scripts, so without them it says "Loading your areas." forever.

## Decision

- **MapLibre GL JS draws the map**, pinned in `apps/web/package.json`, with its script, worker and stylesheet served by the web app and loaded only on the Areas page. It is the one place the web app uses a drawing library; charts stay plain SVG (ADR-0041).
- **The base style is OpenFreeMap's light "liberty" style in both themes**, as `design.md` says. The page around the map follows the theme.
- **The plain SVG map stays as the fallback** when WebGL or the tiles are missing, with a line that says so. Its pins, labels and choosing work the same.
- **The pins read the table's data.** The page passes the same glance promises to the map and the table. No pin, pan, zoom or choice makes a request to Medi's API or Open-Meteo.
- **The chosen area is kept in the browser**, in a React context above the map and the table. It isn't in the address or saved.
- **`/areas-table` is the Areas page without JavaScript.** It waits for every row on the server and answers once. The Areas page's loading page sends a browser with no scripts there.

## Consequences

- A pin no longer opens its area's forecast. It marks the table row, whose name is the link.
- Beside a 420 px map the eight table columns fit only on screens of about 1560 px and wider. Narrower, the table shows one group of columns at a time.
- Opening Areas without JavaScript can cost 54 API requests with 25 areas, under the limit of 120 a minute per user.
- Rejected: a request per pin (cost, and the numbers are already on the page). HTML markers for the pins (up to 25 elements moved on every frame, and labels that overlap; MapLibre's text layer leaves out labels that don't fit). Waiting for every row on `/areas` itself (slower for everyone, to serve browsers without JavaScript). A dark map style (`design.md` keeps the light one).
