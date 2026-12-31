---
title: The live forecast takes its point from the address, and the area header from a layout slot
status: proposed; its area header and `@area` layout slot superseded by ADR-0296
date: 2026-12-25
---

# ADR-0051: The live forecast takes its point from the address, and the area header from a layout slot

## Context

MEDI-88 replaces the mock `/forecast` page with a live one for a point the user types. Medi can't save areas yet, so the point has to travel with the request. The area header sits in the app shell's top bar, which the root layout renders, and a Next.js layout doesn't receive the query string. Until now the header showed the sample's name, fed by the layout.

## Decision

- The point is in the address: `/forecast?latitude=…&longitude=…`. The home page form is a plain GET form to that address, replacing the server action lookup (MEDI-17's form). The page renders on the server for each request and calls the API from there (ADR-0032 still holds).
- The root layout has a parallel route slot, `app/@area`. `@area/forecast/page.tsx` reads the same query string and renders the area header from the same answer; `@area/page.tsx` and `@area/default.tsx` render nothing on other pages, so the header never names a place the page isn't about.
- The page and the slot both call `loadForecast`, wrapped in React's `cache`, so a page view makes one API call. The API's own one-hour cache (ADR-0048) covers repeated views.

## Consequences

- A forecast link can be shared or bookmarked, and the page works without JavaScript.
- Navigation items that link to `/forecast` lose the point until areas can be saved (M5). The Avalanche and Discussion items are left out until their sections return, so no item opens a page without what it names.
- Rejected: a client component in the header reading the query string. It would know the coordinates but not the place name or fetch time without a second call from the browser, which ADR-0032 rules out.
- Rejected: moving the area header out of the shell into the page. It would break the shell layout in `design.md` and the app shell feature.
