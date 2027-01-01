---
title: The area page has a Maps view, and the browser gets NOAA's snow through Medi's web server
status: proposed
date: 2027-01-01
---

# ADR-0959: The area page has a Maps view, and the browser gets NOAA's snow through Medi's web server

This replaces the list of views in [ADR-0315](0315-forecasters-have-their-own-area-page-tabs.md). The rest of it stands.

## Context

Andy asked on 2026-12-31 for a maps section as a tab for each area (MEDI-811). The API already serves NOAA's snow pictures ([ADR-0348](0348-snow-map-pictures-through-the-api.md)) and the stations within 50 miles, but the browser never calls the API ([ADR-0032](0032-web-calls-api-from-the-server.md)), and a map library needs an address for each picture.

## Decision

- **Eight views:** `view=overview|charts|avalanche|discussion|tomer|snowpack|maps|history`. Maps needs only the point, so it also shows while the weather forecast is failing.
- **Three signed-in web routes** pass on a picture, NOAA's numbers at a point, and the stations. They are routes and not server actions, because the map library fetches pictures by address and the browser can cancel a route's request ([ADR-0128](0128-header-search-calls-a-web-route.md)).
- **The browser keeps a picture for an hour,** as the API allows, and the address holds the analysis's time, so a new analysis is a new address.
- **The view's code is a script of its own,** loaded when the view opens.

## Consequences

- The small map leaves the Snowpack view, which makes one request fewer.
- Each picture passes through the web server as well as the API. At most 4 are needed for the first view, and none for zooming in.
- An opening makes up to 12 API requests, more than any other view and well under the limit of 140 a minute.

## Alternatives considered

- **Embed NOAA's own map.** NOAA refuses to be shown in another site's page.
- **Let the browser fetch from NOAA.** It would need a new host in the content security policy, and NOAA would see every reader.
- **Keep the small map in Snowpack too.** Two maps of the same stations and places, one without snow.
