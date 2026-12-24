# Location lookup

The home page takes a latitude and longitude and shows the place name, elevation and time zone for that point (MEDI-17).

## Product

- Type a latitude (-90 to 90) and a longitude (-180 to 180) in decimal degrees, for example `39.115` and `-107.658`, and press **Look up**.
- The page shows the place name, the county, state and country, the elevation in feet and metres, the IANA time zone (for example `America/Denver`) and the coordinates the API used.
- A value that is empty, not a plain decimal or out of range gets a message under its field. The API is not called.
- If the API refuses the coordinates, is down or answers with something unreadable, the page says so in one sentence and the form still works.
- While a lookup runs, the button is disabled and the page says "Looking up the location...".
- The form works without JavaScript too: the browser posts it and the server renders the answer.

## Architecture

- `apps/web/app/page.tsx` renders `LocationForm` (`app/location-form.tsx`, a client component using React's `useActionState`).
- The form posts to the server action `lookUpLocationAction` (`app/actions.ts`). It runs on the Next.js server, reads `MEDI_API_URL` and calls the Go API's `GET /location/forecast-point`. The browser never calls the API ([ADR-0032](../architecture/adr/0032-web-calls-api-from-the-server.md)).
- `apps/web/lib/location-lookup.ts` (domain) checks the input and maps the answer to one of four states: idle, invalid, error, found. It owns the `ForecastPointSource` port.
- `apps/web/lib/medi-api-client.ts` (adapter) builds the URL, calls `fetch` with a 10-second timeout and checks the JSON. A 400 from the API means "rejected"; anything else that fails means "unavailable".

## Configuration

| Variable       | Where it is read | Example                                                                        |
| -------------- | ---------------- | ------------------------------------------------------------------------------ |
| `MEDI_API_URL` | Next.js server   | `http://api:8080` (compose), `http://localhost:8080` (`pnpm --filter web dev`) |

Without it, every lookup shows the "couldn't reach the forecast service" message and the server logs `MEDI_API_URL is not set`.

## Known limit

The Go API treats a latitude or longitude of exactly `0` as missing (its `binding:"required"` check rejects zero values) and answers 400, so the page shows "The forecast service couldn't use these coordinates". The fix belongs in the API.
