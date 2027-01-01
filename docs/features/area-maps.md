# Maps view of an area

Maps is a tab on every area's page, between Snowpack and History (MEDI-811). It shows how deep the snow is around the area, with the snow stations on top.

One in, one out: it replaces the small map in the Snowpack view. That map's zones, places, saved areas and card are here now. The station table and the places list stayed in [Snowpack](nearby-stations-and-places.md), with one link here. An old `#nearby-map` link opens Maps.

## Product

- **Where:** every point in the US and Canada, also while the weather forecast is failing.
- **Background,** one at a time: Snow depth (the first), Snow water, or Danger, which is today's avalanche zones as on the [Areas map](areas-map.md).
- **Show,** switches: Stations (on at first) and Places (off at first). The user's other saved areas always show.
- **Address:** `map=depth|water|danger` and `show=stations-places` (or `show=none`) keep the choices, so a shared link opens the same map. A value Medi doesn't know is ignored.
- **Map:** the area is in the middle. The square that always fits is 25 miles across, so a wide screen shows more to the sides. It is 440 px tall and edge to edge on a phone, and 560 px tall above 700 px.
- **Moving it:** on a phone one finger scrolls the page past the map and two fingers move it. With a mouse, drag to move it, and hold Ctrl (Command on a Mac) with the wheel to zoom. The plus and minus buttons always work.
- **Snow:** NOAA's daily estimate in 1 km squares, in [NOAA's colours](snow-map.md). Zooming in enlarges the squares and asks for nothing more.
- **Key,** above the map. For depth, each colour has the amount it starts at, in the page's length unit. For water the colours have no numbers yet: NOAA lists them only in its map service's legend, which Medi hasn't read. The key says so, and a press on the map gives the number.
- **Cards,** one at a time under the map:
  - The area's own, when nothing is pressed: NOAA's depth and water there, the zone and today's danger, and the measured depth of a station within 2 miles. The two depths often differ.
  - A pressed place: NOAA's depth and water there, the zone, the danger, Open forecast and Save.
  - A pressed station: depth, new snow in 24 hours, water, elevation, the reading's date and a link. "List of these stations" has a button for each, for a keyboard or a screen reader.
- **Under the map:** the time NOAA's analysis is for, with its age ([forecast freshness](forecast-freshness.md)), the credits, and "Other maps": NOAA's, the avalanche center's, and USDA's or British Columbia's station map.
- **No NOAA data:** NOAA's grid stops at about 54 degrees north and leaves out Alaska. There the view opens on Danger, the two snow backgrounds are off, and a sentence says why. Stations still show.
- **When something fails:**
  - The detailed map: the plain map shows with Danger, and a sentence says why the snow is off.
  - Some of the snow's pictures: "Bare map doesn't mean no snow there", with Try again.
  - NOAA's numbers, the stations or the places: each has its own sentence with Try again, or the wait when there were too many requests.

To check it: open an area at 390 px wide, press Maps, and scroll past the map with one finger. Press each background, a square and a spot on the map. Then open an area in Alaska.

## Requests

Opening Maps makes at most 12 API requests, or 13 in Canada:

| Requests | What                                                                                                 |
| -------- | ---------------------------------------------------------------------------------------------------- |
| 5        | What [every view asks for](rate-limit.md), with a saved area's video summary. In Canada one more     |
| 1        | The avalanche zones                                                                                  |
| 2        | NOAA's numbers at the area's point, and the stations                                                 |
| 1 to 4   | NOAA's pictures. One is about 150 miles wide at 38 degrees north, and up to 4 meet in the first view |

Another snow background asks for its own 1 to 4 pictures. Zooming out asks for up to about 6 at each step. A press on an unnamed place makes two requests, and on a place or saved area one. The Places switch makes one. So a busy minute (open, Snow water, three steps out, ten presses) is about 55 of the 140 allowed. The browser keeps a picture for an hour.

The page's other views load no map code and make none of these requests.

## Architecture

- `apps/web/app/forecast/maps.ts` (domain): the `SnowMapSource` port, the choices in the address, where NOAA has data, the key, the pins and the cards' words. A later Show switch adds a line to `MARKS`.
- `maps-section.tsx` (server): the zones and the saved areas, then the map, and Other maps.
- `maps-slot.tsx` loads `maps-view.tsx` only when the view shows. `areas/save-button.tsx` is apart from the map for the same reason: the places list in Snowpack uses it.
- `maps-view.tsx` (browser): the controls, the key, the cards and what to ask for. It passes `zone-map.tsx` its parts through the same `layer` as the Areas map's Avalanches, and the snow through `snowMap`.
- `areas/base-map.ts` draws the snow in the zones' place: above the shaded terrain, which would change its colours, and below the names, at 72% and with no smoothing (`snowStyle` in `map-style.ts`). Its tiles are zoom 4 to 7.
- **Web routes:** the browser never calls the API (ADR-0032). `/forecast/maps/point`, `/forecast/maps/stations` and `/forecast/maps/tiles/{layer}/{z}/{x}/{y}` check their input and ask the API with the session's token. `lib/maps-client.ts` is the browser's side; the map library asks for the pictures itself.
- **Tests:** `maps.test.ts`, `maps-view.test.tsx` (on a stand-in for the browser's page), `maps/routes.test.ts`, `lib/snow-map-client.test.ts`, `areas/base-map-drawing.test.ts`, `areas/request-count.test.tsx` and `e2e/maps.spec.ts`. The browser tests use made-up pictures, because the build can't reach NOAA.
- Decision: [ADR-0938](../architecture/adr/0938-maps-view-and-its-web-routes.md). Security: [Maps view](../security/area-maps.md).
