---
title: A snow alert's claim keeps the snow it told, and a warning's claim is named by the source's own links or words
status: proposed
date: 2027-01-01
---

# ADR-0344: A snow alert's claim keeps the snow it told, and a warning's claim is named by the source's own links or words

## Context

The alert check tells each thing once by claiming one Firestore document for it, named by what it tells ([ADR-0323](0323-avalanche-alerts.md)). Two alerts that people can already choose were never sent (MEDI-589): snow over the next 24 hours, and a weather warning. Snow may be told again the same day, but only when the forecast has grown by half, so the check must know what it told. A weather warning gets many updates, and the two countries' sources mark them differently.

## Decision

- **Snow goes by the median of the models,** not the average that the site shows first: one high model moves the average. The message gives the lowest and highest model too.
- **A snow claim keeps the snow it told.** `alertSent` documents of the snow alert get `snowTenths`, the median in tenths of an inch. The day's claims are numbered, `{date}/1`, `{date}/2` and so on. A check reads them in order, stops when the forecast is under one and a half times one of them, and otherwise claims the next number. The create is atomic, so of two checks at once one sends.
- **A US warning is claimed by its message ID and severity.** An update names the messages it replaces, and is old news when one of them was told at its severity or above.
- **A Canadian warning is claimed by its name, publish time and colour** when Environment Canada says `issued`. Nothing links its messages, so a claim for the name, the day and the colour is made on each day a warning holds. An update (`continued`) is old news when there is such a claim for that day or the day before, at its colour or above. Unread avalanche warnings already work this way.
- **The check now calls the National Weather Service and Environment Canada,** only for areas with the alert on, and at most until 3 reads of one of them have failed. Each needs no key.

## Consequences

- Still no Open-Meteo or Claude call. Snow alerts depend on a forecast saved in the last 12 hours, which the daily email leaves each morning.
- A standing warning costs one or two Firestore reads and one refused write a check, for each area and route.
- A Canadian warning that is issued and updated in one night, less than two days after another of the same name, is not told ([R-MEDI-589](../../security/risks/R-MEDI-589.md)).
- A repeated send after a gap in the checks is possible and accepted: twice is better than never.

## Options not taken

- **Snow claims named by steps of half more,** such as 6, 9 and 13.5 in, with no stored number. A forecast that goes from 8.9 to 9.0 in would be told again.
- **One "last told" document for each area.** Two checks at once would need a transaction on it (see ADR-0323).
- **The NWS event number (VTEC) to name a US warning.** It starts again each year, so old claims, which never expire, would hide new warnings. NWS's own list of replaced messages is enough.
