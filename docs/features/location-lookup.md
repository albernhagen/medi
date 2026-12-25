# Location lookup

The home page took a latitude and longitude and showed the place name, elevation and time zone for that point (MEDI-17). Since MEDI-88 the home page form leads to the [live forecast](live-forecast.md) instead, which shows the place, elevation and time zone with the forecast. The lookup's domain (`lib/location-lookup.ts`) and its API call (`getForecastPoint`) stay; the form checks input with the same rules. The sections below describe the lookup as it was built.

## Product

- Type a latitude (-90 to 90) and a longitude (-180 to 180) in decimal degrees, for example `39.115` and `-107.658`, and press **Look up**.
- The page shows the place name, the county, state and country, the elevation in feet and metres, the IANA time zone (for example `America/Denver`) and the coordinates the API used.
- A value that is empty, not a plain decimal or out of range gets a message under its field. The API is not called.
- Medi covers the US and Canada. For a point outside both, such as Chamonix, the page says "Medi covers only the US and Canada. This point is outside both." It does not say a service is down. Canadian points, such as Rogers Pass (51.3014, -117.5200), return elevation, place name and time zone like US points.
- If the API refuses the coordinates, is down or answers with something unreadable, the page says so in one sentence and the form still works.
- While a lookup runs, the button is disabled and the page says "Looking up the location...".
- The form works without JavaScript too: the browser posts it and the server renders the answer.

## Architecture

- `apps/web/app/page.tsx` renders `LocationForm` (`app/location-form.tsx`, a client component using React's `useActionState`).
- The form posts to the server action `lookUpLocationAction` (`app/actions.ts`). It runs on the Next.js server, reads `MEDI_API_URL` and calls the Go API's `GET /location/forecast-point`. The browser never calls the API ([ADR-0032](../architecture/adr/0032-web-calls-api-from-the-server.md)).
- `apps/web/lib/location-lookup.ts` (domain) checks the input and maps the answer to one of four states: idle, invalid, error, found. It owns the `ForecastPointSource` port.
- `apps/web/lib/medi-api-client.ts` (adapter) builds the URL, calls `fetch` with a 10-second timeout and checks the JSON. A 400 from the API means "rejected"; a 404 with `"code": "not_covered"` means "not covered"; anything else that fails means "unavailable".

## Coverage

A source can answer three ways: data, not covered here, or failed. The API's `location` service calls USGS (elevation) and OpenStreetMap (place and country code) in parallel. When both answers are in, it checks the country code first: only `us` and `ca` are covered, so a point elsewhere returns `ErrNotCovered` even if USGS failed (outside North America USGS fails with a 500 or a "Call failed" body, not a clean "no data"). The handler answers `ErrNotCovered` with HTTP 404 and `{"error": "...", "code": "not_covered"}`, which a client can tell apart from a 500. A USGS failure for a US or Canadian point stays a 500 and the page shows the "couldn't reach" message. Later Canada tickets reuse this three-way result.

## Configuration

| Variable       | Where it is read | Example                                                                        |
| -------------- | ---------------- | ------------------------------------------------------------------------------ |
| `MEDI_API_URL` | Next.js server   | `http://api:8080` (compose), `http://localhost:8080` (`pnpm --filter web dev`) |

Without it, every lookup shows the "couldn't reach the forecast service" message and the server logs `MEDI_API_URL is not set`.
