# Nearby stations and places on the forecast page

Each forecast page has a "Nearby stations and places" section in its Snowpack view, under "Snowpack this season": a table of up to 3 nearby snow stations with their measurements, a small map of the point, and up to 5 nearby peaks, passes and ski areas, each with Save (MEDI-306).

One in, one out: the section replaces the page's single "Measured snow depth" section, whose 30-day chart now opens under each station's row. The new route `GET /places/around` replaces nothing: `GET /places/search` finds places by name, `GET /places/nearby` only lists places users saved within a mile, and neither can answer which named peaks are around a point.

## Product

- The section shows on every page with a forecast, for US and Canadian points. It is in the page's [Snowpack view](area-views.md).
- Its three parts load after the forecast, each on its own. A slow or failed part has its own sentence and never hides another.
- **Map**, 360 px tall, with the point in the middle as a ringed dot:
  - Avalanche zones filled with today's danger colour, as on the [Areas map](areas-map.md), with the same key and credits.
  - A square for each station, labelled with its name and depth. Pressing one scrolls to its table row and puts focus on it.
  - A small open dot for each nearby place that isn't saved, and a dark dot for each of the user's other saved areas. Pressing a dot opens the Areas map's card (name, elevation, zone and danger, Open forecast, Save) with no request.
  - A finger reaches a square or a dot from 22 px away, and the nearest one wins ([Areas map](areas-map.md), Touching a pin).
  - Pressing anywhere else drops a pin and opens the same card after one place lookup. A place already saved shows "Saved as …" in place of Save.
  - The first view holds every station and nearby place. Moving the map asks Medi for nothing, and the map never asks for a forecast.
  - The base map's script loads only when the map is within 300 px of the screen. Without WebGL, or when the base map can't load, the plain map shows and the table and list work the same.
- **Station table**, nearest first: name, elevation and distance, depth, new snow over 24 hours, 3 days and 7 days, water content and air temperature. Under the name, when its latest reading was taken: "Reading from Mon, Dec 28, 1:00 AM MST (9 hours ago)" ([forecast freshness](forecast-freshness.md)). A missing value is a dash. A note says new snow is the rise in the measured depth.
  - On a phone (700 px and narrower) each station stacks: its name, then its six values in two rows of three, each with its label.
  - Pressing a SNOTEL station's row opens its [30-day depth chart](measured-snow-depth.md) under it, one row at a time. The days are asked for on the first press.
  - A British Columbia station's row links to the province's data page and opens no chart, because Medi has no 30-day depth for it. The licence statement shows under the table.
  - Stations in range that didn't answer are named under the table.
- **No station within 15 miles** (most of Canada, the eastern US): one sentence in the table's place.
- **Places:** each has its kind, elevation, distance and direction ("Peak, 12,890 ft, 1 mile north"), a link to its forecast, and Save, which opens the [add-place sheet](add-a-place.md) (MEDI-349). A place already saved says "Saved". An elevation USGS doesn't give is left out. The place at the point itself isn't listed. OpenStreetMap and Photon are credited.

To check it: `docker compose up --build`, sign in, open the forecast for Red Mountain Pass and press Stations. Press a square, a row, a dot and Save, at 360 px and 1280 px wide in both themes.

## Stations for a wider map

The section's table keeps its 3 stations within 15 miles. `GET /snow/stations/map` answers every station within 50 miles for the Maps tab: [snow stations for the Maps tab](snow-stations-map.md).

## `GET /places/around`

`GET /places/around?latitude=37.8986&longitude=-107.7123` answers the named peaks, passes and ski areas within 10 miles, nearest first, at most 5:

```json
{
  "places": [
    {
      "name": "Red Mountain No 3",
      "kind": "peak",
      "latitude": 37.9124,
      "longitude": -107.7187,
      "elevationFeet": 12890,
      "distanceMiles": 1,
      "bearingDegrees": 340
    }
  ]
}
```

- `kind` is `peak`, `pass` or `ski area`. `elevationFeet` is `null` when USGS gave none, never 0. `bearingDegrees` runs clockwise from north.
- A name that OpenStreetMap holds twice comes back once, at its nearest point. A place within 0.1 mile is the point itself and is left out.
- A missing or out-of-range point is 400 `invalid_point`; no token is 401; Photon failing, or the day's nearby calls being spent, is 503 `search_unavailable`.
- **Caps:** one Photon request and at most 5 USGS requests for a new point. The answer is kept in memory for 24 hours by point rounded to 4 decimals (about 11 m), at most 1,000 points; for 1 hour when an elevation is missing, and 30 seconds after a failure. One API process makes at most 1,000 of these Photon requests (`places.MaxNearbyCallsPerDay`) and 2,500 USGS elevation requests (`places.MaxElevationCallsPerDay`) in a UTC day, across every user. [Place search](place-search.md) counts its Photon requests apart, so neither can stop the other. Once the elevation requests are spent, places come back without elevations.

## Architecture

- **API domain** (`apps/api/internal/places/nearby.go`): `Service.Nearby`, the `ElevationProvider` port, and the range, kind, duplicate, distance and bearing rules. `Provider` gains `Near`.
- **API adapters:** `internal/providers/photon` asks `https://photon.komoot.io/reverse` with a 17 km radius and 6 OpenStreetMap tags (hills are left out, so they can't fill the 20 results before a pass or ski area); `usgsElevations` in `cmd/api/placesaround.go` wraps the USGS client. The build sandbox can't reach Photon, so the request follows its documentation and hasn't been tried against the live service.
- **Web domain** (`apps/web/app/forecast/nearby.ts`): the `SnowStationsSource` and `NearbyPlacesSource` ports, the table's rows, the list's lines, the sentences, and the map's pins and first view.
- **Web adapter** (`apps/web/lib/medi-api-client.ts`): `getNearbyStations` and `getNearbyPlaces`, 15 seconds each. Both answers are untrusted: one odd station or place makes that answer unreadable.
- **Section** (`nearby-section.tsx`): on the server, three Suspense boundaries over four answers: stations, places, avalanche zones and saved areas. The "Right now" line and Sources read the same stations answer.
- **Presses** (`nearby-view.tsx`): the client components. `actions.ts` has the two server actions, `stationDepthAction` (`GET /snow/depth` at the station's own place; another station's days are never shown as its own) and `lookUpNearbyAction` (`GET /location/forecast-point`). Save opens the add-place sheet, or posts `saveAreaAction` without JavaScript.
- **Shared map** (`apps/web/app/areas/zone-map.tsx`): the map itself, taken out of the Areas map so both pages use it.
- **Requests:** the section is in the [Snowpack view](area-views.md), which makes 7 requests; three of them are for this section (stations, places and zones). A row's first opening and a press on an unnamed point make one each. See [rate limit](rate-limit.md).
- Tests: `nearby.test.ts`, `nearby-page.test.tsx`, `nearby-view.test.tsx` (presses, on a stand-in for the DOM), `e2e/touch-targets.spec.ts` (taps beside each marker, on both maps, in Chromium), `lib/nearby-places-client.test.ts`, `lib/snow-stations-client.test.ts`; in the API `internal/places/nearby_test.go`, `internal/providers/photon/client_test.go`, `cmd/api/placesaround_test.go`.
- Checked in headless Firefox at 360 and 1280 px in both themes, with a fake API. That browser had no WebGL, so the station squares and open dots were seen on the plain map only.
- Decision: [ADR-0206](../architecture/adr/0206-nearby-places-from-photon-reverse.md). Security: [nearby stations and places](../security/nearby-stations-and-places.md).
