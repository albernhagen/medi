# Place search API

`GET /places/search` finds places in the US and Canada by name, so the web app can offer a search box in place of the latitude and longitude fields (MEDI-283, [ADR-0114](../architecture/adr/0114-photon-place-search.md)). Nothing in the web app calls it yet; the search box is a later ticket.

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
- At most 2,000 Photon requests per UTC day from one API process, across every user (`places.MaxProviderCallsPerDay`). Once they are spent, a new query answers 503 `search_unavailable` until midnight UTC; cached queries and typed coordinates still answer.
- One Photon request per new query, for 20 results, with a 3-second timeout and a 1 MB body cap, and Medi's provider User-Agent.

## Architecture

- `apps/api/internal/places` (domain): the `Provider` port, query checks, the coordinate parse, the country filter, kind names, ranking and the cache. Tests: `places_test.go`, with a fake provider.
- `apps/api/internal/providers/photon` (adapter): calls `https://photon.komoot.io/api/` and maps GeoJSON features, longitude first, to the domain's candidates. Tests: `client_test.go` against `testdata/search_red_mountain_pass.json`, a sample written in Photon's shape because build sandboxes can't reach it.
- `apps/api/cmd/api/places.go` (entry point): reads `q` and `limit`, calls the domain and writes the answer or the error. Tests: `places_test.go`.
- Security: [place search](../security/place-search.md).
