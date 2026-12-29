# Avalanche zone outlines with today's danger

`GET /avalanche/zones` returns the outline of every US avalanche forecast zone with its danger for today, so the Areas page map can shade each zone (MEDI-284). The map itself is a later ticket; until then no page calls the route.

## Product

- Signed-in users only, like every other API route. The per-user limit of 60 requests a minute applies.
- The answer is a GeoJSON FeatureCollection. Each feature is one zone: `id` (avalanche.org's zone id), a `MultiPolygon` geometry of `[longitude, latitude]` points, and `properties`:
  - `center`: the avalanche center's name, such as "Bridgeport Avalanche Center". `centerId`: its short id, such as `BAC`.
  - `zone`: the zone's name.
  - `danger`: today's single rating for the zone, 1 (Low) to 5 (Extreme). It is `null` when the center is off-season, gave no rating, or the rating has expired or has no expiry time. No rating is never 0.
  - `link`: the center's forecast page (only an `http` or `https` address; empty when avalanche.org gave none).
  - `validUntil`: when the rating expires, or `null` when avalanche.org gave no usable time.
- Two extra members sit beside `features`: `stale` (true when avalanche.org failed and this is an older copy) and `fetchedAt` (when avalanche.org gave this copy).
- Outlines are simplified on the server. Every original point stays within 150 m of the new outline, and points are rounded to 4 decimal places (about 11 m), so no point moves more than about 160 m. avalanche.org's 1 MB answer becomes about 150 KB (93 zones in the recorded sample).
- Danger is checked against each zone's expiry time on every request, so a copy that is still fresh never shows a rating that has expired since.
- Canadian zones are not included yet (MEDI-352). Avalanche Canada's client has only point-forecast and public-report calls. Its forecast areas and products need recorded answers before the adapter is written: run `go test -tags integration -run 'TestCaptureSnapshots/avcan' ./cmd/snapshot/` from `apps/api` on a machine that can reach `api.avalanche.ca`. It saves both answers to `apps/api/internal/providers/avcan/testdata/`.

## Answers

| Case                                                         | Status | Body                                                                               |
| ------------------------------------------------------------ | ------ | ---------------------------------------------------------------------------------- |
| A copy under 30 minutes old, or a fresh one                  | 200    | The FeatureCollection with `stale: false`                                          |
| avalanche.org failed and there is a copy under 24 hours old  | 200    | The same copy with `stale: true`                                                   |
| avalanche.org failed and there is no copy under 24 hours old | 503    | `{"error": "the avalanche zone map is unavailable", "code": "source_unavailable"}` |

## Architecture

- `apps/api/cmd/api/avalanche_zones.go` is the entry point: it calls `avalanche.ZonesService.GetZones` and maps the zones to its own GeoJSON response types.
- `apps/api/internal/avalanche/zones.go` (domain) keeps one shared copy for all users. It asks avalanche.org's map layer when the copy is 30 minutes old, at most once a minute while avalanche.org fails, and holds a lock across the call so requests that arrive together make one call. It reads each zone's `end_date` in the zone's own time zone. `simplify.go` simplifies the outlines (Douglas-Peucker, 150 m) once per copy.
- `apps/api/internal/providers/nac` (adapter) is the same avalanche.org client the forecast route uses, through a client of its own. Its map layer now keeps each polygon's rings apart (`Polygons()`), so holes stay holes, and reads the center's name and the zone's time zone.
- This copy is separate from the forecast route's one-hour zone map cache, because it needs the 24-hour stale copy and a 30-minute refresh. Together they make at most 3 map-layer calls an hour while avalanche.org answers. See [avalanche forecast](avalanche-forecast.md).
- Security: [avalanche zones](../security/avalanche-zones.md).
