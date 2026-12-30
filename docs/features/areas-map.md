# Areas map

The Areas page opens with a map (MEDI-323). Each avalanche forecast zone is filled with today's danger colour, the saved areas are pins, and a click on any other place shows its name, zone and danger, with buttons to open its forecast or save it. It uses two API routes that already exist: [avalanche zones](avalanche-zones.md) and [location lookup](location-lookup.md).

## Product

- **Zones:** each US and Canadian zone is filled with its danger colour at half strength (`design.md`, Avalanche danger), with a thin outline in quiet text. A zone with no rating today (off-season, expired) has an outline and no fill. Hovering a zone shows its name, center and rating as a tooltip.
- **Key:** under the map, the five levels with number and word ("1 Low" to "5 Extreme") and "No rating". Then a quiet line credits the sources that gave zones, with links ("Today's avalanche danger from avalanche.org and Avalanche Canada."), and says so when some zones are an older copy.
- **Pins:** each saved area is a dark dot that links to its forecast, like the table's names. The first view fits every saved area with room around it, at least 3 degrees across. With no areas it shows the western US and southern Canada.
- **Moving the map:** drag to pan, or use the + and − buttons (44 px) at the top right to zoom. With the map focused, the arrow keys pan, + and − zoom, Enter or Space picks the place at the centre, and Escape closes the card. Panning and zooming never ask the API for anything. The centre can't be dragged past longitude ±180 or latitude ±85, and a click off the edge of the world does nothing. On a phone, a swipe that starts on the map pans the map, not the page.
- **Clicking a place:** a click or tap that moves less than 6 px, away from a pin, drops a blue temporary pin and opens a card under the map:
  - the place name from the lookup ("Looking up this place…" until it answers; the point's coordinates when it has no name) and its elevation in feet;
  - "Zone: Grand Mesa, Colorado Avalanche Information Center" and "Danger today: 3 Considerable" with its swatch, taken from the zones already on the page. Otherwise "Danger today: No rating", "Not in an avalanche forecast zone." or "Avalanche danger isn't available.";
  - **Open forecast**, a link to `/forecast?latitude=…&longitude=…`;
  - **Save**, once the lookup has answered: the same add-area action as the forecast page's "Save this area", named after the place (or its coordinates). It says "Saving…", then "Saved as Mesa Lakes."; the page reloads its list, so the new pin and table row appear. A refusal (such as the 25-area limit) says why;
  - **Close**, which removes the card and the temporary pin.
    A point outside the US and Canada says "Medi covers the US and Canada only." with no Open forecast or Save. A failed lookup says Medi couldn't look the place up; Open forecast and Save still work. The rate limit says how long to wait.
- **Zones didn't load:** the map still shows, with its pins, and one plain line says the danger isn't available right now and to reload in a few minutes. No key is shown. Past the rate limit, the line says how long to wait.
- **Loading:** the map streams in on its own after the list, with "Loading the map." in its place until then, so a slow zones answer never holds up the table.
- **Base map:** there is no base map (roads, terrain, borders) yet. The zone outlines and pins are the only drawing. MEDI-304 plans OpenFreeMap tiles under the map ([ADR-0169](../architecture/adr/0169-content-security-policy.md) already allows their host); when it lands, the zones, pins and card move onto it and keep the rules above.

To check it: `docker compose up --build`, sign in, open Areas: the zones are shaded and the key is under the map. Click inside a zone away from a pin: the card shows the place, zone and danger; press Save and the new area appears in the table.

## Architecture

- **Domain** (`apps/web/app/areas/areas-map.ts`): the `AvalancheZonesSource` and `PlaceLookupSource` ports, `zoneAt` (which zone holds a point, holes excluded), the Web Mercator projection, the first view, pan and zoom limits, the click-or-drag rule, and the card's sentences. No React, Next.js or network code.
- **Adapter** (`apps/web/lib/medi-api-client.ts`): `getAvalancheZones` (`GET /avalanche/zones`, 15-second timeout) and `lookupPlace` (`GET /location/forecast-point`, 15-second timeout). Both answers are untrusted: every zone, rating and point is checked, a rating outside 1 to 5 or `null` makes the answer unreadable, source links must be `https`, and more than 1,000 zones or 400,000 points counts as not loaded.
- **Entry points:** `app/areas/page.tsx` asks for the zones once per page load, alongside the list, through `load.ts`'s `avalancheZones`, which never rejects. `app/areas/areas-map-slot.tsx` waits for them inside a Suspense boundary and passes the pins and the server actions to the map. `app/areas/actions.ts`'s `lookupPlaceAction` checks the point (plain decimal degrees in range) before it calls the API, once per click; a missing or refused session goes to sign-in and back to Areas. Save is the existing `saveAreaAction`. The browser never calls the API (ADR-0032).
- **Map** (`app/areas/areas-map-view.tsx`): a client component that draws an SVG. Zone outlines are drawn once in world units; panning and zooming only change the `viewBox`, so they redraw nothing and make no request. A newer click replaces an older one's answer.
- **Requests:** opening Areas makes one more request than before (the zones), so 28 with 25 areas; each click makes at most one. A Save makes `POST /areas`, then Next.js renders the Areas page once more in the action's answer. See [rate limit](rate-limit.md).
- Tests: `app/areas/areas-map.test.ts` (zone lookup, projection, view, click rule, sentences), `app/areas/areas-map-view.test.tsx` (shading, key, pins, the card's states), `lib/areas-map-client.test.ts` (both API calls and their checks), `app/areas/page.test.tsx` (the page with and without zones, Save, the lookup action's checks and sign-in redirect) and `app/areas/request-count.test.tsx` (one zones request per load, one lookup per click). Dragging and clicking in a real browser have no automated test (the repo has no browser test tool).
- Security: [areas map](../security/areas-map.md).
