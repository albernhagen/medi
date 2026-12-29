---
title: The header search box asks a Medi route on the web server, which asks the API
status: proposed
date: 2026-12-29
---

# ADR-0128: The header search box asks a Medi route on the web server, which asks the API

## Context

MEDI-310 puts a search box in the header of every signed-in page. It lists places as the user types, so the browser has to ask for them without loading a new page. Until now the browser has never fetched data itself: every page is rendered on the Next.js server, which calls the Go API (ADR-0032). The API is a private Cloud Run service and stays that way (ADR-0085, ADR-0086). Its `GET /places/search` (ADR-0114) answers signed-in users only.

## Decision

- **A JSON route on the web server.** `GET /search/places?q=` (`apps/web/app/search/places/route.ts`) reads the HttpOnly session cookie, asks the API's `GET /places/search` with its token through `medi-api-client.ts`, and answers `{"ok": true, "places": [...]}`, `{"ok": false, "failure": "rate_limited" | "unavailable"}`, or 401 `{"ok": false, "failure": "signed_out"}`. It sends `Cache-Control: private, no-store`. The browser never sees the API's address or the token.
- **A results page for no JavaScript.** The box is a GET form to `/search?q=`, rendered on the server from the same call. A latitude and longitude pair redirects to that point's forecast without calling the API.
- **Layers.** `app/search/places.ts` (domain) holds the place type, the `PlaceSearchSource` port, the checks on an untrusted answer, the links and the messages. `lib/medi-api-client.ts` implements the port. `lib/places-client.ts` is the browser's adapter for the Medi route. The combobox's key rules are pure functions in `app/search/combobox.ts`.
- **Caps.** The box waits 300 ms after the last key and drops a search the user typed past. The browser waits 8 seconds for the route, the route 5 seconds for the API. Every call still counts against the API's 60-a-minute per-user limit (ADR-0093), and the API's own cache and daily Photon cap apply (ADR-0114).

## Consequences

- ADR-0032's rule holds: the browser talks only to Medi's web server. This is the first route the browser fetches as data; later type-ahead features can follow the same shape.
- The route is reachable by anyone, but without a session cookie it answers 401 and calls nothing. A cross-site page can't read its answer (no CORS headers), and it changes nothing, so it needs no CSRF token.
- The root layout reads the session cookie to decide whether to draw the box, so every page renders on demand.
