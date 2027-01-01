# Places

Finding places by name, the named places near a point, and the checked list of official places.

## Search

`GET /places/search?q=` finds up to 8 places in the US and Canada by name, for the header search box: the official places that match, at most 5, then results from the map. The `internal/places` domain package owns the `Provider` port, checks the query (2 to 80 characters), answers a typed latitude and longitude pair itself, keeps only US and Canadian places, names each kind in plain words, ranks natural features, passes, ski areas and towns above streets and shops, leaves out map results that are one of the listed official places, and caches each normalised query for 24 hours (at most 1,000 queries). It reads the official places straight from `internal/officialplaces`, another domain package with no I/O ([ADR-0940](../adr/0940-official-places-first-in-place-search.md)).

Its adapter, `internal/providers/photon`, calls Photon at `photon.komoot.io` with a 3-second timeout. On a failure the official places still answer, with `mapUnavailable`; with none it is 503 ([ADR-0114](../adr/0114-photon-place-search.md), [feature](../../features/place-search.md)).

The web portal's header box on every signed-in page asks it as the user types through the web server's own JSON route `GET /search/places`, which sends the session's token; the browser still never calls the API. Without JavaScript the box submits to `/search`, a results page rendered on the server from the same call ([ADR-0128](../adr/0128-header-search-calls-a-web-route.md)).

## Named places near a point

`GET /places/around` asks the same adapter's reverse search for the 5 nearest named peaks, passes and ski areas within 10 miles of a point, with their elevations from USGS, and keeps each point's answer for 24 hours; `/forecast` lists them and draws them, the stations and the avalanche zones on the Areas page's map component ([ADR-0206](../adr/0206-nearby-places-from-photon-reverse.md), [feature](../../features/nearby-stations-and-places.md)).

## Official places

`GET /places/official` answers well-known ski areas, passes, peaks and touring and sledding zones with their official names, all of them or those near a point. The `internal/officialplaces` domain package reads them from a YAML file built into the binary, so the route makes no outside call and reads no store. The file changes only by pull request. `cmd/officialplaces check` compares its entries with the live location lookup and place search, through the package's `Lookups` port ([ADR-0336](../adr/0336-official-places-in-a-checked-in-file.md), [feature](../../features/official-places.md)).

`GET /places/nearby` answers the ones within 1 mile of a point, nearest first, at most 5, so a client can offer a known place before saving a point. A saved area is on an official place or is the user's own, which no other user sees, except that the owner sees a coarse [candidate row](../../features/admin-status.md) for a spot two or more users saved. `internal/areas` reaches the list through its own `Places` port, adapted in `cmd/api`. `internal/placeregistry` holds the rules every place shares: name, kind, point and distance ([ADR-0355](../adr/0355-places-are-official-or-private.md), [feature](../../features/place-registry.md)).
