---
title: The areas dashboard is the page after sign-in, and the return path may name it
status: proposed; its add form and kept home page coordinate form superseded by ADR-0139
date: 2026-12-26
---

# ADR-0070: The areas dashboard is the page after sign-in, and the return path may name it

## Context

MEDI-97 adds `/areas`, a dashboard of the user's saved areas. Before it, a sign-in without a return path stayed on `/sign-in`, and [ADR-0062](0062-every-api-route-needs-sign-in.md) let the return path be only a forecast address (`/forecast?…`). A signed-out visitor who opened the dashboard could not come back to it, and a friend who signed in had nowhere to go.

## Decision

- A sign-in without a return path goes to `/areas`.
- The return path may also be `/areas` or `/areas?…` (the dashboard with a point filled in, for "Save this area"). Every other rule of ADR-0062 stays: the path must parse to that path on this site and hold no backslash, space or control character, and at most 512 characters.
- `/areas` is rendered on the Next.js server with the session's token, and adding an area is a server action, as sign-in is. The browser never calls the API (ADR-0032).

This changes one rule of ADR-0062 (which pages the return path may name) and leaves the rest in force.

## Consequences

- One more page a link can send a visitor back to after sign-in. It is on this site, so the redirect stays closed; the tests in `app/sign-in/return-path.test.tsx` cover the new paths and the near misses (`/areasx`, `//areas`, `/areas/../sign-in`).
- The home page's coordinate form stays as the way to look up a point without saving it.
