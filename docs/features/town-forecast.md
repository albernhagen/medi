# Environment Canada town forecast and alerts for a Canadian point

`GET /weather/town-forecast?latitude=&longitude=` returns, for a point in Canada, Environment Canada's forecast for the nearest town, the weather alerts whose area holds the point, and a link to Avalanche Canada's Mountain Weather Forecast (MEDI-75). It is the Canadian counterpart of [the NWS forecast discussion](weather-discussion.md): NWS answers 404 for Canadian points, and Environment Canada has no matching discussion. US points keep the NWS discussion; nothing is replaced. A Canadian point's forecast page shows it ([town forecast and alerts on the page](town-forecast-page.md), MEDI-120).

## Product

- Latitude and longitude are checked as in `GET /weather/discussion`: both required, -90 to 90 and -180 to 180. Otherwise 400.
- **Town forecast** (`townForecast`): `status` is `ok`, `none` (no town in the largest search box, which reaches at least 330 km from the point) or `failed`. With `ok`, `town` has the town's `id`, `name`, `region`, `latitude`, `longitude`, `distanceKm` from the point, `issuedAt`, `url` (the town's page on weather.gc.ca) and `periods` (about 13, each with `name` such as "Today", `label` such as "Friday", and `text`).
- The text is quoted word for word, in Environment Canada's metric units. It is a valley forecast for the named town, never the forecast for the point; the response's `note` says so.
- **Alerts** (`alerts`): `status` is `ok` or `failed`. With `ok`, `items` is the list, empty when there are none. With `failed`, `items` is left out and `error` says the alerts are unknown: a failed lookup never looks like "no alerts". Each alert has `type` (warning, watch, advisory, statement), `name`, `text` (unchanged), `status`, `areas`, `publishedAt`, `expiresAt` and `eventEndsAt`. Warnings come first.
- Only alerts whose polygon holds the point, that have not ended (`status_en` "ended") and have not expired are returned. Ended alerts stay in Environment Canada's feed with a future expiry and sometimes no text, so they are dropped on status. An alert with no readable expiry time is kept rather than risk hiding a warning. The same alert comes back once per area it covers; it is returned once, with each area's name that holds the point.
- `mountainWeatherForecast` links to https://www.avalanche.ca/weather/forecast. It has no API, so it is a link only.
- `source` carries the credit line "Data Source: Environment and Climate Change Canada" and the licence link, which the licence asks for. Nothing in the response claims official status or endorsement.

## Answers

| Case                                               | Status | Body                                                                     |
| -------------------------------------------------- | ------ | ------------------------------------------------------------------------ |
| Point in Canada, at least one part worked          | 200    | The fields above; each part has its own `status`                         |
| Out-of-range or missing coordinates                | 400    | `{"error": "..."}`                                                       |
| Point outside Canada (US, elsewhere, open sea)     | 404    | `{"error": "...", "code": "not_covered"}`; Environment Canada not called |
| Both the town forecast and the alert lookup failed | 502    | `{"error": "the town forecast source failed", "code": "source_failed"}`  |

## Architecture

- `apps/api/cmd/api/townforecast.go` is the entry point: it parses the query, calls `weather.TownForecastService.GetTownForecast` and maps the report to the response. It does not use the NWS service.
- `apps/api/internal/weather/townforecast.go` (domain) checks the coordinates, decides whether the point is in Canada, finds the nearest town, filters and merges alerts, and caches both.
- **In Canada** is decided offline from the point's time zone (the same `tzf` lookup the forecast uses): the zone must be one used only in Canada, such as `America/Vancouver` or `America/Whitehorse`. The time zone map follows the border, so Point Roberts and Skagway count as US. A point with no Canadian zone gets `not_covered` with no outbound call.
- **Nearest town**: the domain asks for towns in a box around the point, half-heights 0.25, 0.75, 1.5 and 3 degrees of latitude, with longitude widened for the latitude. It picks the nearest to the exact point by great-circle distance. It stops at the first box that must hold the nearest town for every point in the cell (see Caching), since a nearer town could sit just outside otherwise. Near White Pass the second box finds Carcross. A cell that is not cached costs at most 4 town calls.
- **Caching**, in memory per API process, 1,000 cells each. A cell is 0.1 by 0.1 degrees, so nearby points share the calls. The cache holds every town that is nearest to some point in the cell and every alert that touches it; the nearest town and the alerts are then worked out for the exact point. A cached cell costs no call. Times kept: town forecast 15 minutes, alerts 5 minutes, any failure 1 minute; "no town" is kept 15 minutes. Cached alerts are checked against their expiry on every answer. The two lookups run together and requests that arrive together share one call (`internal/ttlcache`).
- `apps/api/internal/providers/eccc` (adapter) calls `https://api.weather.gc.ca/collections/citypageweather-realtime/items` and `.../weather-alerts/items` with `f=json` and `bbox`; the alert box is the cell, so the whole country (284 alerts, 1.4 MB) is never fetched. It asks for up to 500 features, the API's own default, and fails when the API says more matched than it sent, so a cut answer never looks complete. It sends the configured User-Agent and no cache headers, reads at most 8 MB of a town answer and 2 MB of an alert answer, and stops at 14,000 town and 14,000 alert requests a UTC day per API instance, counted apart so that town lookups can't use up the alerts' calls (Environment Canada's policy allows 86,400; up to 3 instances send at most 84,000, [ADR-0140](../architecture/adr/0140-per-user-rate-limit-across-instances.md)). It reads Polygon and MultiPolygon geometry, with holes, and positions with more than two numbers.
- The town forecast collection is marked experimental by Environment Canada; a change in its shape shows as `failed` for the town part only.
- Decision: [ADR-0053](../architecture/adr/0053-environment-canada-town-forecast.md). Security: [town forecast](../security/town-forecast.md).
