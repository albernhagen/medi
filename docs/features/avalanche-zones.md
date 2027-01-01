# Avalanche zone outlines with today's danger

`GET /avalanche/zones` returns the outline of every US and Canadian avalanche forecast zone with its danger for today, so the Areas page map can shade each zone (MEDI-284; Canadian zones MEDI-352). The [Areas map](areas-map.md) (MEDI-323) calls it once per page load.

## Product

- Signed-in users only, like every other API route. The per-user limit of 140 requests a minute applies.
- The answer is a GeoJSON FeatureCollection. Each feature is one zone: `id` (the source's own zone id as text: avalanche.org's number such as `"2690"`, or Avalanche Canada's area id; unique within one source), a `MultiPolygon` geometry of `[longitude, latitude]` points, and `properties`:
  - `center`: the avalanche center's name, such as "Bridgeport Avalanche Center". `centerId`: its short id, such as `BAC`.
  - `zone`: the zone's name.
  - `source`: `avalanche-org` or `avalanche-canada`, the source the zone came from.
  - `danger`: the zone's single rating, 1 (Low) to 5 (Extreme), for today unless `ratingDate` is there. For a US zone it is avalanche.org's map rating. For a Canadian zone it is the highest of the alpine, treeline and below-treeline ratings. It is `null` when the center is off-season, gave no rating, or the rating has expired or has no expiry time. No rating is never 0.
  - `ratingDate`: only when `danger` is for a later day than today in the zone's time zone, as from a forecast published in the afternoon (MEDI-885): that day, `YYYY-MM-DD`.
  - `link`: the center's forecast page (only an `http` or `https` address; empty when avalanche.org gave none).
  - `validUntil`: when the rating expires, or `null` when avalanche.org gave no usable time.
- Three extra members sit beside `features`: `stale` (true when a source failed and its zones are an older copy), `fetchedAt` (when the oldest copy among the sources that gave zones was fetched) and `sources`.
- `sources` has one entry for avalanche.org and one for Avalanche Canada: `id`, `name` and `url` (the credit and link to show with that source's zones, such as "Avalanche Canada" and `https://avalanche.ca/`), `status` and `fetchedAt`. `status` is `ok`, `stale` (an older copy, because the source failed) or `failed` (the source failed and has no copy under 24 hours old, so the map has none of its zones; `fetchedAt` is then `null`).
- Canadian zones come from Avalanche Canada's forecast areas, which include Parks Canada, Kananaskis and Avalanche Québec. `center` is the forecaster's name, such as "Parks Canada", and `link` is the zone's page on avalanche.ca.
- A Canadian forecast rates whole days. The zone's danger is the rating of today on the forecast's own calendar. A forecast issued in the afternoon rates from the next day on, so until midnight its first day stands in, as on Avalanche Canada's own map. A forecast whose days have all passed, or that says "no rating" or "early season" on every band, gives `null`.
- Outlines are simplified on the server. Every original point stays within 150 m of the new outline, and points are rounded to 4 decimal places (about 11 m), so no point moves more than about 160 m. avalanche.org's 1 MB answer becomes about 150 KB (93 zones in the recorded sample).
- Danger is checked against each zone's expiry time on every request, so a copy that is still fresh never shows a rating that has expired since.

## Answers

| Case                                                          | Status | Body                                                                               |
| ------------------------------------------------------------- | ------ | ---------------------------------------------------------------------------------- |
| Both sources have a copy under 30 minutes old, or a fresh one | 200    | The FeatureCollection with `stale: false` and both sources `ok`                    |
| One source failed and has a copy under 24 hours old           | 200    | Its older zones with the other's, `stale: true`, and that source `stale`           |
| One source failed and has no copy under 24 hours old          | 200    | The other source's zones alone, and that source `failed`                           |
| Both sources failed and neither has a copy under 24 hours old | 503    | `{"error": "the avalanche zone map is unavailable", "code": "source_unavailable"}` |

## Architecture

- `apps/api/cmd/api/avalanche_zones.go` is the entry point: it calls `avalanche.ZonesService.GetZones` and maps the zones to its own GeoJSON response types.
- `apps/api/internal/avalanche/zones.go` (domain) keeps one shared copy for all users. Each source has its own copy, lock and clock: it is asked when its copy is 30 minutes old, at most once a minute while it fails, and its lock is held across the call so requests that arrive together make one call. While a copy is fresh its source is not asked. The two sources are asked at the same time, so a slow one does not hold the other up. It reads each zone's `end_date` in the zone's own time zone. `simplify.go` simplifies the outlines (Douglas-Peucker, 150 m) once per copy.
- `apps/api/internal/providers/nac` (adapter) is the same avalanche.org client the forecast route uses, through a client of its own. Its map layer now keeps each polygon's rings apart (`Polygons()`), so holes stay holes, and reads the center's name and the zone's time zone.
- `apps/api/internal/providers/avcan/zones.go` (adapter) adds two calls to Avalanche Canada's client: `GET /forecasts/en/areas` (the outlines, a GeoJSON FeatureCollection) and `GET /forecasts/en/products` (today's forecast for every area, each in the point forecast's layout). The domain joins them by area id. An area with no forecast is left out. Both must answer, or the Canadian source counts as failed. That is 2 calls every 30 minutes at most.
- The recorded answers are `apps/api/internal/avalanche/testdata/avcan_areas_response.json` and `avcan_products_response.json` (2026-12-29, 25 areas). To refresh them, run `go test -tags integration -run 'TestCaptureSnapshots/avcan' ./cmd/snapshot/` from `apps/api`.
- This copy is separate from the forecast route's one-hour zone map cache, because it needs the 24-hour stale copy and a 30-minute refresh. Together they make at most 3 map-layer calls an hour while avalanche.org answers. See [avalanche forecast](avalanche-forecast.md).
- Security: [avalanche zones](../security/avalanche-zones.md) and [Avalanche Canada](../security/avalanche-canada.md).
