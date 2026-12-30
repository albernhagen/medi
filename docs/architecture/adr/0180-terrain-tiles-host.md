---
title: The browser may load elevation tiles from Terrain Tiles on AWS for the Areas map's shaded terrain
status: proposed
date: 2026-12-30
---

# ADR-0180: The browser may load elevation tiles from Terrain Tiles on AWS for the Areas map's shaded terrain

## Context

The Areas page map is a bare drawing: zone shapes and pins on white, so a reader can't tell where anything is (MEDI-516). Andy asked for towns, roads, water, borders and shaded mountains under the avalanche zones. OpenFreeMap's "liberty" style (`tiles.openfreemap.org`, already allowed by ADR-0169) gives towns, roads, water, borders, peaks and parks, but no shaded terrain. Shading needs elevation tiles.

Terrain Tiles on AWS (`elevation-tiles-prod.s3.amazonaws.com`, the open tiles Tilezen's joerd project built and AWS's open data programme hosts) serve worldwide elevation as 256 px PNG tiles in the "terrarium" encoding (heights packed into the red, green and blue values), zoom 0 to 15. No key. Checked live on 2026-12-30: a tile answers 200 `image/png` with `Access-Control-Allow-Origin: *`, so the browser's map library can read its pixels. It covers the US and Canada.

## Decision

- **The browser may load from `https://elevation-tiles-prod.s3.amazonaws.com`**, in `img-src` and `connect-src` only. The map library draws a hillshade (shaded relief) layer from these tiles as a `raster-dem` source with `encoding: "terrarium"`, `tileSize: 256`, `maxzoom: 15`.
- **`child-src 'self' blob:`** joins the policy. The map library starts its workers from `blob:` URLs; `worker-src` already allows that, and browsers older than `worker-src` (Safari before 15.5) read `child-src` instead. `'self'` keeps frames from Medi allowed, as `default-src` did before.
- **The tile address is the only thing sent.** The browser sends it no cookie of Medi's (another host), no area names and no coordinates beyond the tile numbers the map needs for the part in view.
- **The map credits the tiles** in its corner, with a link to the full credit list (`https://github.com/tilezen/joerd/blob/master/docs/attribution.md`), and in the Areas page's sources.
- **This amends ADR-0169**, whose policy table lists one outside data host; there are now two. Its status line names this ADR.

## Consequences

- The policy test (`apps/web/proxy.test.ts`) lists the terrain host with exactly `img-src` and `connect-src`, and fails on any other outside host.
- AWS sees each viewer's IP address and which map area they view, as OpenFreeMap does (R-MEDI-516 in `docs/security/areas-map.md`).
- If the bucket goes away or slows down, the map shows without shading; the zones, pins and labels don't depend on it.
- Rejected: OpenFreeMap has no elevation tiles. MapTiler and Mapbox terrain need a key and an account (cost and a secret in the browser). Self-hosting elevation tiles costs storage and egress Medi's $10 budget doesn't cover. A hillshade baked into raster tiles would need a third host and couldn't sit under the vector labels.
