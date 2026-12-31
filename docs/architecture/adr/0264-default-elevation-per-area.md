---
title: Each saved area has one default elevation, stored only when it isn't the place's own
status: proposed
date: 2026-12-31
---

# ADR-0264: Each saved area has one default elevation, stored only when it isn't the place's own

Adds to [ADR-0161](0161-derived-elevation-forecast.md) (up to three elevations an area, worked out from one stored forecast) and [ADR-0067](0067-saved-areas-in-firestore.md) (saved areas). Their rules stand.

## Context

An area can follow three elevations, but the Areas table's main row and the daily email always used the place's own. Someone who skis 1,500 ft above a pass had to open the table's extra rows to see their number, and never saw it in the email. Andy asked to save one elevation as the area's default for what the list shows (MEDI-652).

## Decision

- **Where it is stored.** One optional number, `defaultElevationFeet`, on `users/{uid}/areas/{areaId}`. It belongs to the user's area, never to the shared place, so two people who saved one place can differ.
- **No value means the place's own elevation.** Picking the place's own removes the field, so that default keeps following the place if its elevation is corrected. Existing areas need no migration.
- **It names an elevation by its feet.** An area's elevations have no IDs. Feet match to the whole foot, as the web's address and editor already use them.
- **It is checked when set and again on every read.** `PATCH /areas/{id}` takes only an elevation the area follows. Replacing the elevations with a list that lacks the default clears it in the same write. If a stored default still doesn't match, such as after two changes at once, every reader uses the place's own.
- **The glance and the email are worked out at the default.** Both use the derived columns of ADR-0161, from the forecast at the point's own elevation. Snow, the good-snow flag, the rain or thaw note and the kind of snow move with height. Gusts and freezing levels don't.
- **No Open-Meteo call for a default.** The glance works every elevation out in the one read it already makes. The email reads each point once, keeps that forecast for the rest of the run (at most 60 points), and works each area's default out from it, through a provider that can't call Open-Meteo. It doesn't rely on the Open-Meteo memory cache, which holds only 20 points.
- **Out of range falls back.** When the default is over 6,000 ft from the elevation the location lookup gives the point, the glance and the email use the point's own, and the glance marks that one.

## Consequences

- The glance's `weather`, `goodSnow` and `thawNote` are now for the entry of `elevations` marked `default`, not always the first entry.
- The stored AI summary is shared between people and stays at the point's own elevation, so in one email its snow can differ from the table's.
- `firestore.rules` doesn't change: it refuses every client, and only the API and the email job read the field.

## Alternatives considered

- **Store the position in the list.** The editor replaces the whole list, so removing the second of three would silently make another elevation the default.
- **Store a flag on the elevation entry.** It needs a rule for none or two flags, and the editor's `PUT` would drop it unless every client sent it back.
- **A route of its own.** `PATCH` on the area already changes one of its fields, so no new route is needed.
