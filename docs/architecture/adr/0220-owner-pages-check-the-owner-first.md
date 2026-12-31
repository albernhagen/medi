---
title: Owner pages check the owner with GET /me before they render
status: proposed
date: 2026-12-31
---

# ADR-0220: Owner pages check the owner with GET /me before they render

## Context

ADR-0149 had the web app use `GET /me`'s owner flag only to show a link. The invites page was a 404 for others because its one API call answered 403 `not_owner`. MEDI-606 moves it into `/admin`, which will hold more owner tools, each loading and failing on its own. A section that can't load must not decide who may see the page.

## Decision

- Every owner page asks `GET /me` on the Next.js server (`ownerCheck` in `apps/web/app/admin/load.ts`) before it renders anything.
- Not the owner is a 404. No session, a refused one or an uninvited email goes to sign-in. No answer shows a "didn't load" sentence and nothing else.
- The API still checks the owner on every owner route. The page check grants nothing.

## Consequences

- Each visit to `/admin` costs one more API call, and only the owner and people who type the address make it.
- When `GET /me` fails, the owner can't use `/admin` even if the other routes work. This also applies to the reload after a change, so the change's message is replaced by the "didn't load" sentence.
- A new section needs its API route to check the owner, and nothing more on the page.
