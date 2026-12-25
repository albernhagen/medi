# Location lookup

The API's `GET /location/forecast-point` returns the place name, elevation and time zone for a latitude and longitude (MEDI-17). The weather and avalanche routes use the same lookup. The web home page once showed its answer; since MEDI-88 the form leads to the [live forecast](live-forecast.md), which shows the same facts, so the web app no longer calls this route.

The web app's rules for a typed point are in `apps/web/lib/coordinates.ts`: plain decimal degrees, latitude -90 to 90 and longitude -180 to 180. Anything else gets a message under its field and the API is not called.

## Coverage

A source can answer three ways: data, not covered here, or failed. The API's `location` service calls USGS (elevation) and OpenStreetMap (place and country code) in parallel. When both answers are in, it checks the country code first: only `us` and `ca` are covered, so a point elsewhere returns `ErrNotCovered` even if USGS failed (outside North America USGS fails with a 500 or a "Call failed" body, not a clean "no data"). The handler answers `ErrNotCovered` with HTTP 404 and `{"error": "...", "code": "not_covered"}`, which a client can tell apart from a 500. A USGS failure for a US or Canadian point stays a 500 and the forecast page says it couldn't load. Later Canada tickets reuse this three-way result.
