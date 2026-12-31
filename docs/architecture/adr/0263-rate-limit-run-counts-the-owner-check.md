---
title: The rate limit stays 120 with the owner check counted, and a rename counts as one view
status: proposed; its limit of 120 superseded by ADR-0315
date: 2026-12-31
---

# ADR-0263: The rate limit stays 120 with the owner check counted, and a rename counts as one view

This adds to [ADR-0172](0172-per-user-rate-limit-sized-from-page-requests.md), which sized the per-user limit of 120 requests a minute from what pages ask for and said to revisit it when a page asks for more.

## Context

The main navigation now asks `GET /me` on every signed-in page loaded in full, to show the owner's Admin item (MEDI-639). ADR-0172's guarded run saves and renames five areas, 36 seconds apart, so two areas fall in one minute.

That run counted a rename as the `PATCH` plus a forecast page of two views. Next.js renders only one view in a rename's answer (`apps/web/app/areas/request-count.test.tsx`). With the old count and the new `GET /me`, an area would be 66 requests and a minute 132.

## Decision

- **The limit stays 120.**
- **The guarded run counts a rename as the `PATCH` plus one view,** the busiest: 9 requests. An area is then 15 to open, 35 to save with five nearby places and 9 to rename: 59, or 118 a minute. `apps/api/cmd/api/ratelimit_test.go` replays it.

## Consequences

- The busiest minute of that run has 2 requests to spare.
- A person who also switches views between the steps can pass the limit. For example, Overview and Snowpack before and after the save (7 each), the save (20), a rename on Snowpack (9) and Snowpack once more (7) is 64 an area and 128 a minute. Without the owner check that was 61 and 122, so the limit already refused it.
- Past the limit the page says "Too many requests" and when to try again. If people see that, or a page asks for more, raise the limit in a new ADR.

## Alternatives considered

- **Raise the limit.** It also raises what one account can send, for a run that still fits.
- **Don't count `GET /me`.** It changes the API, which MEDI-639 doesn't ask for, and makes one route unlimited.
