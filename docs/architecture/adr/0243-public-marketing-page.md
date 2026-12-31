---
title: The marketing page at /welcome is the one public page
status: proposed
date: 2026-12-31
---

# ADR-0243: The marketing page at /welcome is the one public page

## Context

[ADR-0143](0143-the-whole-web-portal-needs-sign-in.md) put every page behind sign-in, because Andy asked on 2026-12-29 that nothing on the site be public (MEDI-413). On 2026-12-30 Andy asked for "a marketing page that is publicly available". `/welcome` was built for that behind sign-in (MEDI-591). This opens it (MEDI-592).

## Decision

This amends ADR-0143. Its check in front of every route stays.

- **`/welcome` is the only public page.** It joins `OPEN_PATHS` by its exact address. Nothing under or next to it opens. Every other page, the API and all data stay behind sign-in and invites.
- **Signed out, `/` goes to `/welcome`** (307). Signed in it still goes to `/areas`. Every other closed address still goes to `/sign-in`.
- **The page is the same for everyone.** `proxy.ts` removes the request's cookies before the page and its layout run, and renews no session for it. It shows only fixed text and invented sample data, and asks nothing of the API or any outside service.
- **Search engines may list it.** It overrides the root layout's `noindex` and names a title, description, canonical address (from `MEDI_PUBLIC_URL`) and Open Graph text. Every other page keeps `noindex`.
- **`/robots.txt` is public and blocks nothing.** A crawler has to read a page to see its `noindex`. It names no path.

A second public page needs a new ADR.

## Consequences

- A visitor without an account can learn what Medi does, and that it is invite only.
- Anyone can find the site through a search engine. They reach the web server, which is capped at one instance, so heavy traffic could slow Medi for invited people ([security notes](../../security/public-marketing-page.md)).
- The deploy's smoke check still holds: 307 from `/` and 200 from `/sign-in`.
- What the page claims is now public. The content rules in [welcome-page.md](../../features/welcome-page.md) matter more.
