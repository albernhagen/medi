---
title: CAIC's Regional Discussion is read from CAIC's own JSON for one account only
status: accepted; its one-account limit superseded by ADR-0144
date: 2026-12-26
---

# ADR-0068: CAIC's Regional Discussion is read from CAIC's own JSON for one account only

## Context

The Colorado Avalanche Information Center (CAIC) writes a Regional Discussion for the Northern, Central and Southern Mountains that is longer than the text it shares through avalanche.org (MEDI-84). Its site's map page reads it, with no key, from `https://avalanche.state.co.us/avid/`: `products/all?productType=regionaldiscussion&includeExpired=true` (3 items, 17 KB) and `products/all/area?...` (the 3 regions' outlines as GeoJSON, 90 KB). robots.txt answered 404 on 2026-12-26, so there is no rule today.

CAIC's terms (https://avalanche.state.co.us/terms-use) prohibit "computerized 'robots' or 'data mining'", with no exception for personal use, and say misuse may lead to access being revoked. Andy was told this and accepted it on 2026-12-26, for Andy's own account only. Everyone else gets a link to CAIC's site.

## Decision

- A new adapter, `internal/providers/caic`, reads robots.txt and the two JSON answers with the API's normal User-Agent. No HTML scraping.
- The account check is on the server. `MEDI_CAIC_OWNEREMAIL` names the one account; `GET /avalanche/discussion` compares it with the verified email the sign-in check puts in the request context. Any other account gets the link only, and the API asks CAIC nothing. The shared `GET /avalanche/forecast` answer never holds the text. The setting has no default, so the feature is off until it is set.
- The API asks only when the owner opens a point whose avalanche.org center is CAIC. The two answers cover all of Colorado, so each is cached once: the text until the earliest expiry in it, at least an hour and at most a day; the outlines for a day; robots.txt for a day. A failure is kept for an hour, so each request is tried at most once an hour. Nothing is fetched on a schedule, except for the owner's daily digest ([ADR-0102](0102-caic-discussion-in-the-owners-daily-digest.md)).
- If robots.txt disallows the pages for Medi or for all robots, or CAIC answers 401, 403 or 429, the API stops asking for a day and the page shows the link. It never works around a block.
- The text goes through `SanitizeHTML`, and the page parses it again into React elements. An expired discussion shows only that it expired.

## Consequences

- At most about four requests an hour to CAIC in the worst case, and usually one text request per CAIC issue, whatever the traffic.
- CAIC may still revoke access; the link keeps working for everyone if it does.
- If CAIC changes the shape, only the adapter and its tests change, and the section falls back to "couldn't load" with the link.
- Anyone who sets `MEDI_CAIC_OWNEREMAIL` takes on the terms risk Andy accepted. The setting stays out of the repo.
