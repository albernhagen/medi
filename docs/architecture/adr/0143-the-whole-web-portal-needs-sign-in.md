---
title: The whole web portal needs a session, checked in front of every route
status: proposed; its open list extended by ADR-0212 and ADR-0303 (/sw.js), and by ADR-0343 (the five addresses Claude calls); sessions renewed before the check by ADR-0223; amended by ADR-0243 (/welcome is public)
date: 2026-12-30
---

# ADR-0143: The whole web portal needs a session, checked in front of every route

## Context

[ADR-0062](0062-every-api-route-needs-sign-in.md) put every API data route behind sign-in but left the home page open, and each page did its own redirect. Signed out, a visitor could still see the home page form, the page links, the loading screens and the "not found" page. Andy asked on 2026-12-30 that Medi show nothing without sign-in (MEDI-413).

## Decision

- **One check in front of every route.** `apps/web/proxy.ts` (Next.js runs it before any page) sends a request without the `medi_session` cookie to `/sign-in`, with the page to come back to. A new page is private unless someone adds it to the open list.
- **The open list is short and tested.** `OPEN_PATHS` in `app/sign-in/session.ts`: `/sign-in`, its two Google routes, `/icon.svg`, and `/search/places`, which answers 401 itself because a script calls it. Built scripts, styles and fonts under `/_next/static` stay open, since the sign-in page needs them; they hold no user or forecast data. A test walks `app/` and fails when any other route answers without a session.
- **The cookie is only looked for, not checked.** The API still checks the token on every call. A made-up cookie shows an empty page frame at most, then the first API call sends the visitor to sign-in. Checking the token here too would add an API call to every request.
- **Server actions pass through.** They check the session themselves and answer in a format a redirect would break.
- **No home page.** `/` goes to `/areas`, or to sign-in when signed out. The page links show only with a session.
- **Search engines are told not to list the site**, with a `noindex` tag on every page.

## Consequences

- The deploy's smoke check expects 307 from `/`, so a release whose check stopped working fails before it gets traffic.
- The sign-in page itself stays reachable by anyone. Hiding that too would need a login in front of Cloud Run (IAP), which this does not add.
- This replaces ADR-0062's "the home page and `/sign-in` stay open".
