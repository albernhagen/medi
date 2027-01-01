---
title: The web app sends a content security policy that allows only Medi, Google sign-in and OpenFreeMap tiles
status: proposed; its one outside data host amended by ADR-0180 (the browser also loads elevation tiles from elevation-tiles-prod.s3.amazonaws.com); form-action amended for /connect only by ADR-0343
date: 2026-12-30
---

# ADR-0169: The web app sends a content security policy that allows only Medi, Google sign-in and OpenFreeMap tiles

## Context

Until now the web app sent no content security policy (CSP: the browser rule for which hosts a page may load from or send data to). ADR-0032 says the browser talks only to the Next.js server, and nothing in the browser enforced it. The Areas page map (MEDI-304) will be the first thing in the browser that loads from outside Medi: map tiles, fonts and sprites from OpenFreeMap at `tiles.openfreemap.org`. Andy approved outside map tiles, and only them, on 2026-12-29. Sign-in sends the browser to Google (ADR-0095), so a strict form rule must allow that too.

## Decision

- **`apps/web/proxy.ts` sets an enforced `Content-Security-Policy` header on every response it handles**: pages, route handlers, server actions and sign-in redirects. Only the built files under `/_next/static/` skip it; they are scripts, styles and fonts, not pages. The policy is built by one pure function, `apps/web/lib/content-security-policy.ts`.
- **Scripts run only from Medi or with a fresh nonce** (a random value, 16 bytes, new for each request). Next.js reads the nonce from the policy on the request and puts it on its own scripts; the root layout puts it on its inline theme script. `next dev` adds `'unsafe-eval'`, which React needs only in development; a production build never has it.
- **The policy:**

  | Directive         | Sources                                                     |
  | ----------------- | ----------------------------------------------------------- |
  | `default-src`     | `'self'`                                                    |
  | `script-src`      | `'self'`, the nonce (`'unsafe-eval'` in `next dev` only)    |
  | `style-src`       | `'self'`, `'unsafe-inline'`                                 |
  | `img-src`         | `'self'`, `data:`, `blob:`, `https://tiles.openfreemap.org` |
  | `font-src`        | `'self'`, `https://tiles.openfreemap.org`                   |
  | `connect-src`     | `'self'`, `https://tiles.openfreemap.org`                   |
  | `worker-src`      | `'self'`, `blob:`                                           |
  | `object-src`      | `'none'`                                                    |
  | `base-uri`        | `'self'`                                                    |
  | `form-action`     | `'self'`, `https://accounts.google.com`                     |
  | `frame-ancestors` | `'none'`                                                    |

- **Every allowed outside host, and why:**
  - `https://tiles.openfreemap.org`, in `img-src`, `connect-src` and `font-src`: the Areas map's vector tiles, sprites and map fonts (glyphs). It learns the viewer's IP address and which map area they view (the tile addresses), never the account, email or area names: the browser sends it no cookie of Medi's and no area data.
  - `https://accounts.google.com`, in `form-action` only: the sign-in page's Google button is a form that Medi answers with a redirect to Google's sign-in page, and browsers check a form's redirects against `form-action`. The browser loads no script, frame or data from Google; the code trade stays on the server (ADR-0095).
- **Inline styles stay allowed.** React's `style` prop renders `style` attributes, which a nonce can't cover, and the forecast charts and Areas table use them. `'unsafe-inline'` in `style-src` lets CSS, not script, run; a nonce would also turn `'unsafe-inline'` off, so style-src has none.
- **`blob:` in `worker-src` and `img-src`** is for MapLibre, the map library MEDI-304 adds, which starts its workers from blob URLs and may draw images from them.
- **This amends ADR-0032.** The browser still never calls the Go API or any other outside service for data; the one exception is the map tile host above. Its status line now names this ADR.

## Consequences

- An injected `<script>` without the nonce, or a script from another site, does not run, and a page can't send data to any host but Medi and the tile host.
- Every page must render per request (no static pages), because the nonce is new each time. The root layout already reads cookies, so every page already did.
- Adding an outside host now needs a change to `content-security-policy.ts`, its test in `apps/web/proxy.test.ts` (which fails on any host not in its list), and a new ADR.
- The policy has no report endpoint, so a blocked load shows only in the browser console.
- Rejected: hashes for the inline theme script (Next.js's own inline scripts change per page, so they need the nonce anyway); `'strict-dynamic'` (it makes browsers ignore `'self'`, and every script Medi loads is already from Medi or carries the nonce); a report-only policy first (the ticket asks for an enforced one, and the header test covers the pages); `upgrade-insecure-requests` (it would break the local stack, which serves over plain HTTP).
