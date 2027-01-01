# Place search API

`GET /places/search` finds places in the US and Canada by name, for the header search box on every signed-in page (MEDI-283, [ADR-0114](../architecture/adr/0114-photon-place-search.md); the box: MEDI-310, [ADR-0128](../architecture/adr/0128-header-search-calls-a-web-route.md)).

## Product

- Signed-in users only, like every other API route, and inside the 60-a-minute per-user rate limit.
- `q` is the text typed, 2 to 80 characters after spaces are collapsed; anything else answers 400 with code `invalid_query`. `limit` is optional, a whole number from 1 up; larger asks are cut to 8.
- The answer is `{"places": [...]}`, at most 8 places, best first. Each has:
  - `name`, such as "Red Mountain Pass".
  - `kind` in plain words: peak, pass, town, ski area, trailhead, lake or other.
  - `region`: county or district, state or province, and country, such as "San Juan County, Colorado, United States".
  - `latitude` and `longitude`.
- Only places in the US and Canada come back. Peaks, passes, ski areas, towns, trailheads and lakes come before other places, and those before streets and shops.
- A `q` that reads as a latitude and longitude pair, such as "39.115, -107.658" or "39.115 -107.658", answers that one point (kind other, empty region) without a search. Numbers out of range are searched as text.
- No elevation and no avalanche data: the forecast page looks those up when a place is opened.
- When Photon fails or takes more than 3 seconds, the answer is 503 with code `search_unavailable` and the fixed message "place search is unavailable right now; try again shortly".

## Caps

- Each normalised query (lowercased, spaces collapsed) is kept in memory for 24 hours, at most 1,000 queries, so "Red Mountain" and "red mountain" share one call. A failure is kept 30 seconds.
- At most 2,000 Photon requests per UTC day from one API process, across every user (`places.MaxProviderCallsPerDay`). [Nearby places](nearby-stations-and-places.md) have their own cap of 1,000. Once they are spent, a new query answers 503 `search_unavailable` until midnight UTC; cached queries and typed coordinates still answer.
- One Photon request per new query, for 20 results, with a 3-second timeout and a 1 MB body cap, and Medi's provider User-Agent.

## Architecture

- `apps/api/internal/places` (domain): the `Provider` port, query checks, the coordinate parse, the country filter, kind names, ranking and the cache. Tests: `places_test.go`, with a fake provider.
- `apps/api/internal/providers/photon` (adapter): calls `https://photon.komoot.io/api/` and maps GeoJSON features, longitude first, to the domain's candidates. Tests: `client_test.go` against `testdata/search_red_mountain_pass.json`, a sample written in Photon's shape because build sandboxes can't reach it.
- `apps/api/cmd/api/places.go` (entry point): reads `q` and `limit`, calls the domain and writes the answer or the error. Tests: `places_test.go`.
- Security: [place search](../security/place-search.md).

## Search box in the header (MEDI-310)

### Product

- Every signed-in page's header has, in this order: Medi (it opens Areas; signed out it opens the [marketing page](welcome-page.md) at `/welcome`), the search box ("Search a peak, pass, town or ski area"), "Use my location", then the page links. Signed out, the box and the button don't show.
- Above 1000 px they share one line. At 1000 px and narrower the search box takes the header's full width under the name; on a phone (700 px and narrower) the page links stay in the bottom bar. The forecast's area name and time sit on a line of their own under these. Nothing scrolls sideways at 360 px.
- Typing 2 or more characters lists up to 8 places about 300 ms after the last key, each with its name, kind and region, such as "Red Mountain Pass" and "pass, San Juan County, Colorado, United States".
- Keyboard: Down and Up move through the places (and open the list again after Escape), Enter opens the highlighted place, or the first with none highlighted, and Escape closes the list. A screen reader hears how many places were found and each highlighted place (the WAI-ARIA combobox pattern).
- The Areas page shows the same box in its body, labelled "Find a place", while the user has no saved areas and looks for a place that isn't on [Medi's list](official-places-picker.md), or that list doesn't load ([areas dashboard](areas-dashboard.md), MEDI-666). The header then has no search box (MEDI-723).
- Choosing a place opens `/forecast?latitude=…&longitude=…&name=…`. The name heads the forecast page and names the area when the place is saved ([name in the link](link-place-name.md)).
- A pasted latitude and longitude pair, such as "39.11, -107.65" or "39.11 -107.65", opens that point's forecast on Enter.
- Without JavaScript the box is a form: Enter opens `/search?q=…`, a results page that lists the same places as links. A pair there opens its forecast too.
- No places, a failed search and the rate limit each have their own sentence:
  - "No places match "zzq". Check the spelling, or try a nearby town or peak."
  - "Place search isn't working right now. Try again in a few minutes, or paste a latitude and longitude, such as 39.11, -107.65."
  - "You've searched a lot in the last minute. Wait a minute, then try again."
- "Use my location" asks the browser for its position and opens that point's forecast, rounded to 4 decimals. A refusal shows "Your browser didn't share your location. Allow it in the browser's settings, or search for a place instead." A browser that can't find or share a position gets its own sentence. The button shows only once scripts run, and the position is stored nowhere.

To check it, run the Compose stack, sign in, type "red mountain" in the header at 360 px and 1280 px wide in both themes, then try the arrow keys, Enter and Escape, and turn JavaScript off and press Enter.

### Architecture

- `apps/web/app/search/places.ts` (domain): the `Place` type, the `PlaceSearchSource` port, `toPlaces` (checks an untrusted answer), the links and the messages. `app/search/combobox.ts`: the key rules as pure functions. `lib/coordinates.ts`: `parseCoordinatePair`.
- `lib/medi-api-client.ts` implements the port over `GET /places/search` (5-second timeout; 429 `rate_limited` is the rate limit, anything else "unavailable").
- `app/search/places/route.ts` (entry point): `GET /search/places?q=`, the JSON route the box asks; `app/search/page.tsx`: the `/search` results page. Both go through `app/search/load.ts`, which reads the session cookie ([ADR-0128](../architecture/adr/0128-header-search-calls-a-web-route.md)).
- `lib/places-client.ts`: the browser's adapter for the route (8-second timeout, a search the user typed past is dropped).
- `app/shell/place-search.tsx` and `app/shell/use-my-location.tsx`: client components, each with a view drawn from state alone. The root layout shows them only with a session cookie. Messages use `MessageState` from `components/states.tsx`.
- Tests: `app/search/places.test.ts`, `app/search/search.test.tsx`, `app/shell/place-search.test.tsx`, `lib/places-client.test.ts`, `lib/coordinates.test.ts`, the header order in `app/page.test.tsx` and the layout rules in `app/shell/shell.test.tsx`.
- Security: [header search box](../security/place-search-box.md).

## Enter and Escape in the box

- Enter opens a place only while the list is open: the highlighted one, or with none the first.
- After Escape closes the list, Enter sends the form to the results page (/search), so it never opens a place the user can't see.
- The rules are plain functions in `apps/web/app/search/box.ts` (typing pause, dropped search, signed-out redirect, keys), tested in `box.test.ts`.
