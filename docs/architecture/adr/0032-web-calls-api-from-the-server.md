---
title: The web portal calls the Go API only from its server
status: accepted; its "browser talks only to the Next.js server" amended by ADR-0169 (the browser also loads map tiles from tiles.openfreemap.org)
date: 2026-12-24
---

# ADR-0032: The web portal calls the Go API only from its server

## Context

MEDI-17 (the first page that shows API data: place name, elevation and time zone for a typed latitude and longitude) is the first time the web portal (`apps/web`) reads from the Go API (`apps/api`). The API has no auth, rate limit or CORS setup, and it should never be reachable from the public internet (threat model R3). So the browser can't be the caller.

## Decision

- The browser talks only to the Next.js server. The Next.js server calls the Go API.
- The page's form posts to a Next.js server action (`apps/web/app/actions.ts`), which checks the input and calls the API. The API's base URL comes from the server-only environment variable `MEDI_API_URL` (no `NEXT_PUBLIC_` prefix, so Next.js never puts it in the browser bundle). Compose sets it to `http://api:8080`.
- Web code follows the layer rule: `apps/web/lib/location-lookup.ts` holds the input checks and states with a `ForecastPointSource` port; `apps/web/lib/medi-api-client.ts` is the HTTP adapter, with `fetch` passed in; `app/` only wires them and renders.
- Each API call has a 10-second timeout. The API's JSON is checked field by field before the page shows it.

## Consequences

- The API can stay on a private network when deployed; only the web portal needs a public address.
- Anyone who can load the page can make the Next.js server call the API, so the portal's sign-in (R2) and the API's rate limit (R3) must land before a public deploy (R-MEDI-17 in `docs/security/location-lookup.md`).
- A server action needs no new route file, and Next.js checks the request's `Origin` against its host, so other sites can't post to it.
- Later pages that read API data reuse `medi-api-client.ts` and the same `MEDI_API_URL`.
