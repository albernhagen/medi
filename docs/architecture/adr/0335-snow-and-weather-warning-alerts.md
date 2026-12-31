---
title: The snow alert goes by the middle model, and a weather warning is told apart from its updates per source
status: proposed
date: 2026-12-31
---

# ADR-0335: The snow alert goes by the middle model, and a weather warning is told apart from its updates per source

## Context

The alert check ([ADR-0323](0323-avalanche-alerts.md)) sends each event once by a record named after it. Snow and weather warnings (MEDI-589) don't fit as they are. A snow forecast changes with every model run, and should go again the same day only when it has grown a lot. A weather warning is updated several times, and each update is a new message with a new ID.

## Decision

- **Snow goes by the median of the models**, not the average the pages show, because one high model can pull an average up to the person's amount. It takes at least 3 models. The message gives the lowest to the highest model. This rule and "again when it has grown by half" are Claude's starting values, not Andy's.
- **A snow alert's record holds the inches it told of** (`inches` in `alertSent`). The day's records are numbered: `{date}/1`, then `{date}/2` once the median is 1.5 times what the first holds. The create stays atomic, so of two checks at once one sends.
- **National Weather Service: follow the messages.** An update names the messages it replaces ([ADR-0226](0226-nws-warnings-share-the-canadian-alert-type.md)). Every message seen gets a record with its event name and severity, whether it was told or not. A message is old news when one it replaces has a record under the same name at the same or a higher severity.
- **Environment Canada: go by kind and day.** Its messages have no link to each other. A warning's kind and colour get a record on each day it holds. An update is old news when the same kind has a record of that day or the day before at the same or a higher colour. A message marked "issued" (new) is named by its publish time instead, so a second storm's warning is told; it is old news only when a higher colour of its kind has such a record, since it then most likely lowers that one.
- **The kind** is Environment Canada's code (`alert_code`), and the colour its `risk_colour_en`. Where a field is missing, both come from the title: `orange warning - snowfall`. The two names are from memory, since the build could not reach the service.

## Consequences

- A person can get both "24-hour snow 4 to 8 in" in the morning summary (the likely range) and "2 to 9 in" in the alert (every model).
- If the check doesn't run for more than a day, a Canadian warning that still holds is told a second time.
- In Canada a new warning first seen as an update within a day of another of its kind is missed ([R-MEDI-589](../../security/risks/R-MEDI-589.md)).
- One more document read for each snow alert that is due, and a few for each new update of a US warning.

## Options not taken

- **The average.** It matches the pages' main number, but models of 2, 2, 3, 3 and 20 in average 6.
- **Steps instead of the inches told** (6, 9, 13.5 in). It needs no stored number, but going from 8.9 to 9 in would send a second alert.
- **NWS's event number (VTEC)**, which stays the same over a warning's life. Medi doesn't read it, some warnings have none, and the replaced messages already answer the question.
- **A hash of the warning's name and end time.** An extension changes the end time, so it would be told again.
