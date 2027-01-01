---
title: Place search by name through Photon, behind a places port
status: proposed; what comes first in an answer, and what a Photon failure answers, superseded by ADR-0940
date: 2026-12-29
---

# ADR-0114: Place search by name through Photon, behind a places port

## Context

The redesign (`docs/product/redesign.md`, "Decisions" and "Header") replaces the latitude and longitude fields with a search box that suggests places as the user types. The API has no way to find a place by name. Its geocoder, OpenStreetMap Nominatim, only turns a point into a name here, and Nominatim's usage policy bars search-as-you-type on its public servers, so it can't serve suggestions.

Photon is a free place search over OpenStreetMap data, run by Komoot at `photon.komoot.io`. It needs no key, is built for search as you type, and answers GeoJSON features whose `properties` carry the name, the OpenStreetMap tag (`osm_key`, `osm_value`), county, state, country and two-letter country code, with `geometry.coordinates` as `[longitude, latitude]`. Komoot asks for fair use of the public instance and may throttle heavy users; it publishes no fixed limit.

## Decision

- **A new route, port and adapter.** `GET /places/search?q=&limit=` on the signed-in group, behind the per-user rate limit (ADR-0062, ADR-0093). A new domain package `internal/places` owns the `Provider` port and its `Candidate` type; the adapter `internal/providers/photon` implements it and imports the domain, never the other way round.
- **The domain decides what comes back.** It refuses a query under 2 or over 80 characters (400), answers a typed latitude and longitude pair as one point with no outside call, keeps only places whose country code is US or CA, names each kind in plain words (peak, pass, town, ski area, trailhead, lake, other) from the OpenStreetMap tag, and ranks those kinds above other places and other places above streets, shops and businesses, keeping Photon's order within each group. At most 8 places, each with name, kind, region (county or district, state or province, country), latitude and longitude. No elevation or avalanche data: the forecast page looks those up when a place is opened.
- **Ask Photon narrowly.** English names, 20 results, inside a box around the US and Canada (`bbox=-180,14,-50,84`), so a US place isn't crowded out by a European one. The box also holds Mexico and the Caribbean; the domain drops them by country code.
- **Caps.** Each normalised query (lowercased, spaces collapsed) is cached in memory for 24 hours in `internal/ttlcache`, at most 1,000 queries, with one call at a time per query. A failure is remembered for 30 seconds. Requests time out after 3 seconds, bodies are capped at 1 MB, a redirect off HTTPS is refused, and Medi's provider User-Agent is sent. A failure or timeout answers 503 with a fixed message. One API process makes at most 2,000 Photon calls in a UTC day across every user, and answers 503 for a new query once they are spent, so no number of users or queries can turn Medi into heavy traffic for a free service.

## Consequences

- A signed-in user's typing costs at most one Photon call per new normalised query, and none for a query typed again within 24 hours on the same instance. The 60-a-minute per-user rate limit bounds the rest.
- The cache is per instance and lost on restart, so more instances mean more calls. That is acceptable at Medi's size.
- If Komoot throttles or retires the public instance, search answers 503 until the adapter points at another Photon server. Search is a convenience: a typed latitude and longitude still works without it.
- A point typed as coordinates is not checked for coverage here; the forecast page already answers "not covered" for a point outside the US and Canada.
- The tests use a sample written by hand in Photon's documented shape, because build sandboxes can't reach Photon. A change in Photon's shape shows as empty answers, not wrong ones.

## Alternatives considered

- **Nominatim's search.** Already used for reverse lookups, but its usage policy forbids search as you type.
- **A paid geocoder (Mapbox, Google Places).** Better ranking, but needs a key, an account and a bill, against a $10 a month budget.
- **Host our own Photon.** No outside dependency, but a North America index needs tens of GB of disk and an always-on instance, far over the budget.
- **Filter by OpenStreetMap tag at Photon.** Excluding `highway` would also drop trailheads, which are `highway=trailhead`; ranking in the domain keeps them.
