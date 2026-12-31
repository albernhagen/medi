---
title: The area page is five views of one address, chosen by a query parameter
status: proposed; its list of views superseded by ADR-0315
date: 2026-12-31
---

# ADR-0262: The area page is five views of one address, chosen by a query parameter

This adds to [ADR-0051](0051-live-forecast-point-in-the-address.md): the address names the point, and now also the view.

## Context

An area's page was one page of 17.6 phone screens and 11.3 desktop screens, with more sections planned. Every opening asked the API for everything: 13 calls for a saved US area, one of which costs about 42 of the day's Open-Meteo calls. Andy asked for a sub nav on 2026-12-30.

## Decision

- **Five views, one route.** `/forecast?…&view=overview|weather|avalanche|snowpack|history`. No `view`, or an unknown one, is Overview. The server renders one view and asks the API only for what it shows.
- **One list says where each section lives** (`forecast/page-sections.ts`), and its types require a view.
- **The sub nav's avalanche rating is worth a call in every view.** The API caches that answer.
- **Old section links are moved by the browser,** because a server never sees the part of an address after `#`. One plain function maps a section to its view.
- **The chosen day is in the address too** (`day`), so it carries between views and can be shared.

## Consequences

- Overview makes 6 calls for a saved area in place of 13, and the costly ensemble call happens only in Weather. Someone who opens every view asks for the forecast and the avalanche forecast once per view; both are cached in the API.
- Without JavaScript, an old link to a section opens Overview, which has the danger and the storm but not the others.
- Nothing about one view can be found in another with the browser's page search.

## Alternatives considered

- **A pinned row of jumps on one page.** It leaves 17 screens to scroll and loads everything.
- **A route for each view** (`/forecast/weather`). Every link, the sign-in return and the area header slot match `/forecast`, and each route would repeat the page's loading.
- **Tabs in the browser only,** with everything loaded once. It keeps the full cost of every opening and does nothing without JavaScript.
