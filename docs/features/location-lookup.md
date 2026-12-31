# Location lookup

The API's `GET /location/forecast-point` returns the place name, elevation and time zone for a latitude and longitude (MEDI-17). The weather and avalanche routes use the same lookup. The web home page once showed its answer; since MEDI-88 the form leads to the [live forecast](live-forecast.md), which shows the same facts. Since MEDI-323 the [Areas map](areas-map.md) calls it once per click, for the clicked place's name and elevation.

The web app's rules for a typed point are in `apps/web/lib/coordinates.ts`: plain decimal degrees, latitude -90 to 90 and longitude -180 to 180. Anything else gets a message under its field and the API is not called.

The AI summary asks for the place alone (`GetLocationInfo`), to find the area's [mountain region](mountain-regions.md). It calls only OpenStreetMap, shares the place cache below, and returns `ErrNotCovered` outside the US and Canada.

## Coverage

A source can answer three ways: data, not covered here, or failed. The API's `location` service calls USGS (elevation) and OpenStreetMap (place and country code) in parallel. When both answers are in, it checks the country code first: only `us` and `ca` are covered, so a point elsewhere returns `ErrNotCovered` even if USGS failed (outside North America USGS fails with a 500 or a "Call failed" body, not a clean "no data"). The handler answers `ErrNotCovered` with HTTP 404 and `{"error": "...", "code": "not_covered"}`, which a client can tell apart from a 500. When USGS fails for a US or Canadian point, the service uses Open-Meteo's elevation model instead ([elevation fallback](elevation-fallback.md), MEDI-132); only when that fails too is it a 500, and the forecast page says it couldn't load. Later Canada tickets reuse this three-way result.

## Caching (MEDI-129)

Elevation and place name don't change, so the `location` service remembers them in memory (`internal/ttlcache`), one cache for elevation and one for the place, so a failure of one keeps the other's answer.

- Key: latitude and longitude rounded to 5 decimals (about 1 m). The providers get the same rounded values. The returned coordinates are the ones the caller sent, and the offline time zone lookup uses those too, on purpose: it is exact and costs no call.
- An answer is kept 30 days, a failure 1 minute, and a fallback elevation from Open-Meteo 1 hour. Each cache holds at most 5,000 points; when full, the entry that expires soonest is dropped. That scans the whole cache once per new point, which is short at this size but isn't a defence against a client that asks for endless new points: the API has no rate limit yet (R3 in [go-api.md](../security/go-api.md)).
- Callers that ask for one new point together share one USGS call and one OpenStreetMap call.
- A lookup runs to the end and is stored even if the caller has given up, so a reload after a timeout is fast.
- A point outside the US and Canada is remembered as not covered for 30 days, even though USGS fails there, so a repeat calls nobody. A place answer with no country code (open sea, or an incomplete answer) is also "not covered", but only for 1 minute.
- Restarting the API clears the caches. The clock is the service's `now` field, so tests fix the time.
