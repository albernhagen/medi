---
title: Maps is the area page's eighth view, and the browser gets NOAA's snow through Medi's web server
status: proposed
date: 2027-01-01
---

# ADR-0938: Maps is the area page's eighth view, and the browser gets NOAA's snow through Medi's web server

This changes the list of views in [ADR-0315](0315-forecasters-have-their-own-area-page-tabs.md). The rest of it stands.

## Context

Andy asked on 2026-12-31 for a maps section as a tab for each area (MEDI-811). [ADR-0348](0348-snow-map-pictures-through-the-api.md) has the API serve NOAA's snow pictures. The browser never calls the API ([ADR-0032](0032-web-calls-api-from-the-server.md)), and a map library asks for its pictures by address, which a server action can't answer.

## Decision

- **An eighth view,** `view=maps`, after Snowpack. It replaces the small map in Snowpack.
- **Three web routes** on the Next.js server pass the pictures, the numbers at a point and the stations on, with the session's token: `/forecast/maps/tiles`, `/forecast/maps/point` and `/forecast/maps/stations`.
- **The map asks after it shows,** not the page before: NOAA can take 12 seconds, and the map, the stations and the danger shouldn't wait for it.
- **The choices are in the address** (`map` and `show`), so a shared link opens the same map.
- **The view's code loads only with the view.**

## Consequences

- Each picture passes through two Medi services. At about 10 users that costs nothing extra.
- Maps is the busiest view: up to 13 requests in Canada. The guarded run of ADR-0315 is now at most 132 requests in its busiest minute, of 140.
- Without JavaScript the view shows a loading line and the links to other maps.

## Alternatives considered

- **A frame with NOAA's own map:** NOAA refuses to be shown in one.
- **The page asks for the numbers and stations itself:** fewer routes, but the whole map would wait for the slowest answer.
- **The map in Snowpack, larger:** the other kinds of marks planned for it have nothing to do with the snowpack.
