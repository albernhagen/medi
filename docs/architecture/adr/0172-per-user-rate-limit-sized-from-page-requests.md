---
title: The per-user rate limit is 120 a minute, sized from what pages request
status: proposed; its limit of 120 superseded by ADR-0315
date: 2026-12-30
---

# ADR-0172: The per-user rate limit is 120 a minute, sized from what pages request

## Context

ADR-0093 set the per-user limit to 60 API requests a minute without counting what the web app sends. On 2026-12-30 one account saved and renamed five areas over about three minutes, and forecast and Areas pages said they "didn't load". The API counted up to 62 requests in a minute and no server errors (MEDI-487).

The web app's requests, counted by `apps/web/app/areas/request-count.test.tsx`:

- A forecast page for a saved US point in CAIC's area: 10.
- A save or a rename: 1, plus one more forecast page (11), because Next.js renders the current page again in a server action's answer whenever the action revalidates a path. A rename also called `router.refresh()`, which loaded the page a third time (21); that call is gone.
- Areas with 25 saved areas: 27.

At 60, two areas opened, saved and renamed within a minute (64 requests) reach the limit.

## Decision

- **The default `MEDI_RATELIMIT_PERMINUTE` is 120.** That fits the five-area run above with room to spare, and Areas with 25 areas plus three forecast pages (57). A test in `cmd/api` replays both against the real limiter at the default settings.
- **One limit for every route.** Counting costly routes (Claude, Open-Meteo) apart from cached reads was the other option. It needs a second count per user and a list of which routes cost what, which must be kept in step with every new route. The daily caps already bound cost: Open-Meteo (8,000 weighted calls) and Claude (40 requests) per UTC day.
- **The web app says when the limit was reached.** On 429 `rate_limited` the forecast, avalanche forecast and Areas list show "Too many requests" with the wait from `Retry-After`, not that the data didn't load.

## Consequences

- One account can send up to 120 requests a minute, and up to 240 within a few seconds around a window's end. Each request still passes the sign-in check, and the daily caps still stop any spend past them.
- With `MEDI_RATELIMIT_MAXINSTANCES` at 3, each instance allows 40 a minute, about four forecast pages (ADR-0140). Raise the instance count only after checking these counts again.
- A page that makes more requests should update the counting test and `docs/features/rate-limit.md`, and revisit this number.
