# Maps view of an area

Each area has a Maps tab: NOAA's snow depth on a map round the area, with the snow stations (MEDI-811), the reported avalanches (MEDI-812) and the field reports (MEDI-813) on top. Andy asked for it on 2026-12-31, because friends like to look at snow depth maps.

One in, one out: the avalanches replace the area page's link to the Areas map, which "See on the map" used to open; the link under this map takes its place. The tab itself replaces the small map in the Snowpack view. That map's zones, places, saved areas and place card are here now, and an old `#nearby-map` link opens Maps. Snowpack keeps its station table and places list, with one link to Maps. Three web routes are added for the browser, because it never calls the API. The field reports add one switch and no screen, route or data store, so nothing goes for them.

## Product

- **Where:** `/forecast?…&view=maps`, after Snowpack and before History, for every US and Canadian point, also while the weather forecast is failing.
- **Background,** one at a time: Snow depth (at first), Snow water (the water in the snow) or Danger (today's avalanche zones, as on the [Areas map](areas-map.md)).
- **Show:** Stations (on at first), Places (off at first: peaks, passes and ski areas nearby), Avalanches (on at first, [below](#reported-avalanches)) and Field reports (off at first, [below](#field-reports)).
- **The address** keeps the choices: `map=depth|water|danger`, `stations=off`, `places=on`, `avalanches=off`, `reports=on`, `range=7|season`. A shared link opens the same map, and a change of background or stations asks the server for nothing.
- **The map** opens with the area in the middle and 25 miles across its shorter side. It is 440 px tall and edge to edge on a phone, 560 px on a wider screen. One finger scrolls the page past it and two move it; with a mouse, drag moves it and Ctrl with the wheel zooms. The plain map (below) has no two-finger move, so a phone uses its + and − buttons.
- **It can't zoom out** past the zoom where NOAA's pictures exist, because a map with none would look like bare ground. Zooming in makes the 1 km squares larger and asks for nothing more.
- **The key** has NOAA's 11 colours with the number each starts at, in inches, or centimetres (millimetres for water) when the account reads in metric. No colour means too little snow for NOAA to draw, or no data; the key says so and a press on the place says which.
- **Stations:** a square for each within 50 miles, with its name and depth. A name gives way when two collide; a square never does. A press opens its depth, 24-hour new snow, water, elevation, date and its own page. "List of these stations" has a button for each, for a keyboard or a screen reader.
- **Units:** snow, water, elevations and distances follow the account's units, on every card and in every sentence.
- **Any other place:** a press shows NOAA's depth and water there, then the name, elevation, zone, danger, Open forecast and Save of the Areas map's card. The first card is the area's own point. With a station within 2 miles it also says that station's measured depth, because the two often differ.
- **Under the map:** the date and time NOAA's analysis is for, with its age, "Often lower than nearby stations.", the credits, and "Other maps": NOAA's, the avalanche center's, and the USDA's station map or, in British Columbia, the province's. NOAA's own map can't be shown inside Medi, because it refuses (X-Frame-Options).
- **No NOAA data at the area** (its grid ends at about 54 degrees north and leaves out Alaska): the map opens on Danger, the two snow backgrounds are off, and one line says why. Stations still show. Missing data is never shown as no snow.
- **The detailed map can't load:** the plain map shows the zones, stations and places, and one line says why the snow backgrounds are off.
- **Loading and failures:** no snow is drawn before NOAA has answered for the area's point. NOAA, the stations and the places each have their own sentence and share one Try again button. When a single picture fails, a line says that a place with no colour may still have snow.
- **Offline:** the [installed app](offline-pages.md) keeps no copy of this view.

### Reported avalanches

The [Areas map's Avalanches layer](areas-map.md#product) on this map (MEDI-812), asked for by Andy on 2026-12-31: the same dots, circles, key, card and list.

- **Range:** Last 7 days, Last 30 days (at first) or This season, beside the switch. The field reports share it.
- **Ring:** each dot has a white band with a black edge round it, so it stands out on every snow colour in both themes.
- **Under the map:** how many are in view, the key, the list, the sources, "Medi may not have every report." with a link to the center's own list (CAIC's field reports, another center's site, or Avalanche Canada's public reports in Canada), and "All seasons and filters", which opens the Areas map on this area with the layer on. The filters and the pattern are only there.
- **None:** "No avalanches reported here in this range. Few people report in some places, so this does not mean none happened."
- **Which records** show is the API's choice: an account that may not read CAIC's records gets none.
- **"See on the map"** in the Avalanche view's [recent reports](avalanche-activity.md) opens this tab with the switch on.
- **Requests:** one each time the map stops somewhere new while the switch is on, one more when the page's data is loaded again, and none while it is off.

### Field reports

What people wrote from the mountains, also when nothing slid (MEDI-813). Andy asked on 2026-12-31 to see all observations on each area's map, not only avalanches. They are Avalanche Canada's public reports and, for the accounts that may read its records, CAIC's field reports of this season.

- **Marks:** a diamond for each report in the visible map and range. It is open, or dark in the middle when the report noted cracking or collapsing. The key names both. With more than 500, numbered diamonds count them, and a dark one holds at least one that noted cracking or collapsing.
- **Card:** the date, how far it was from the area, the signs of instability in words, whether the observer saw an avalanche, the first lines of the text as plain text, and a link to the original. Avalanche Canada gives no address for a single report, so its link opens its reports page.
- **Approximate place:** when the source hides the exact place, the card says "Location approximate" and the distance starts with "About". Several reports can then share one point; "Next here" steps through them.
- **A report with an avalanche on the map** shows once, as the avalanche. That avalanche's card then has the report under its own facts. With Avalanches off, such a report has a diamond like the others. It also does when more than 500 avalanches are drawn as circles, because they have no cards.
- **Under the map:** how many are in view and how many noted cracking or collapsing, the key and a list with a button for each.
- **None:** "No field reports here in this range. Few people report in some places, so this does not mean the snow was stable."
- **Requests:** none for field reports while the switch is off. On, they come in the avalanches' request, and turning the switch on or off makes one.

To check it: `docker compose up --build`, sign in, open Red Mountain Pass and press Maps. Press a square, a place, a dot, Snow water and Danger, turn Avalanches off, reload, and scroll past the map with one finger at 390 px. Then open Rogers Pass, turn Field reports on and press a diamond.

## Architecture

- `apps/web/app/forecast/maps.ts` (domain): the `SnowMapSource` and `MapStationsSource` ports, the address's choices, the key's steps, the pins and every sentence. `SWITCHES` lists what Show can turn on; a new one adds a line there and its pins or layer in `maps-view.tsx`. The avalanches are `useAvalanches` from `areas/avalanche-layer-view.tsx`, which asks the Areas map's `GET /areas/avalanches` route.
- **Field reports:** `useAvalanches` asks for them too, with `include=reports`, or `include=onlyReports` while Avalanches is off. `areas/field-reports.ts` has the words, `field-reports-style.ts` the diamonds, drawn as pictures because the map library has only circles, and `field-reports-view.tsx` the key, the list and what the card says. The API leaves out a report whose avalanche is listed one by one ([avalanche activity](avalanche-activity.md#on-a-map), [ADR-0970](../architecture/adr/0970-field-reports-in-the-maps-season-lists.md)).
- `maps-section.tsx` (server) waits for the avalanche zones, the saved areas and the avalanche center. The account's units reach the map through `AccountUnits` ([unit-choice.md](unit-choice.md)). `maps-slot.tsx` loads `maps-view.tsx` with `React.lazy`, so the map's code is in a script no other view loads. `areas/save-button.tsx` is apart from the map for the same reason.
- **Web routes,** signed in and never cached by a shared cache: `GET /forecast/maps/snow/{layer}/{z}/{x}/{y}` (the picture, kept by the browser for an hour; the address holds the analysis's time, so a new analysis is fetched at once), `GET /forecast/maps/point` and `GET /forecast/maps/stations`. They check their input, then ask the API's [snow map](snow-map.md) and [stations](snow-stations-map.md) routes through `lib/medi-api-client.ts`. `lib/maps-client.ts` is the browser's side.
- **Shared map:** `areas/zone-map.tsx` draws it, with a `MapLayer` for the controls, the key and the cards. `areas/base-map.ts` adds the snow as a raster layer over the shaded terrain and under the zones and place names, at 72% with nearest resampling (`snowSource` and `snowLayer` in `map-style.ts`). Its 1024 px pictures of zoom 4 to 7 are drawn from map zoom 5.
- **Requests:** opening the view makes up to 12 to the API, 13 in Canada: 4 that every view makes, the zones, NOAA's point, the stations, the avalanches and at most 4 pictures. Moving the map asks for the avalanches and field reports where it stops, in one request. Places adds 1 the first time, another background at most 4, a press on a place 2, and a press on a station none. See [rate limit](rate-limit.md).
- Tests: `maps.test.ts`, `maps-view.test.tsx`, `lib/maps-client.test.ts` (the API's answers, the routes, the browser's calls), `areas/field-reports.test.ts`, `areas/base-map-drawing.test.ts`, `areas/request-count.test.tsx`, and `e2e/maps.spec.ts` in a real browser with made-up pictures. NOAA's real pictures haven't been seen on this map, because the build can't reach them.
- Decision: [ADR-0959](../architecture/adr/0959-maps-view-and-web-routes-for-the-snow.md). Security: [Maps view](../security/area-maps.md).
