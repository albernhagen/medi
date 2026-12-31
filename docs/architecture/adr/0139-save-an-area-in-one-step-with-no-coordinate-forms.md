---
title: Areas are saved in one step from a forecast, and the web has no coordinate forms
status: proposed; its one-press save superseded by ADR-0210 where JavaScript runs
date: 2026-12-29
---

# ADR-0139: Areas are saved in one step from a forecast, and the web has no coordinate forms

## Context

[ADR-0070](0070-areas-dashboard-after-sign-in.md) made `/areas` the page after sign-in, with an add form that takes a name, a latitude and a longitude. The forecast page's "Save this area" was a link to that form with the point filled in. ADR-0070 also kept the home page's latitude and longitude form as the way to look up a point without saving it.

Since MEDI-310 every signed-in page has a place search in its header that opens a forecast. Typing coordinates is no longer the way people find a place, and two steps to save the place they are already looking at is one too many (MEDI-311).

## Decision

- "Save this area" on a forecast page is a form with one button. It posts the point and the place name the page's heading shows to a server action, which calls the existing `POST /areas` with the session's token. No new API route. The user renames the area afterwards with the Areas page's existing rename (`PATCH /areas/{id}`).
- The name is the place name, cut to the API's 60 characters. A place with no usable name is named by its coordinates, so the save never fails on the name.
- The Areas page has no add form, and the home page and `/forecast` have no latitude and longitude form. `/forecast?latitude=…&longitude=…` still reads its point from the address, for the search, the Areas rows and links.
- A visit to `/` goes to `/areas`. Signed out, every route goes to sign-in first ([ADR-0143](0143-the-whole-web-portal-needs-sign-in.md)).
- A save whose session is missing or refused goes to sign-in and back to the same forecast, through ADR-0070's return-path rule.

This replaces ADR-0070's consequence that the home page's coordinate form stays. Its sign-in and return-path rules are unchanged.

## Consequences

- One press saves one area. The button is disabled while the save runs and stays after a refused save so the user can try again. With no clear answer from the API the area may have been saved, so the button goes and the message links to the Areas page: a second press could save the same point twice.
- The name and point arrive from the browser in hidden fields. They are as untrusted as the typed values were: the web server cuts and checks them, and the API checks them again.
- `/areas?latitude=…&longitude=…` no longer fills anything in. Old links to it open the Areas page as usual.
- A point can be saved only after its forecast has loaded, since the name comes from the forecast's place.
