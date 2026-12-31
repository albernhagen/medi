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
- **The digest saves the forecasts, not the check.** Its emails read none for an area whose daily email is off, so the snow alert would never go there. After the emails the digest gets one for each area with the snow alert on that has none from the last 3 hours, within the emails' 60 points a run and the digest's daily Open-Meteo total. The check itself still makes no call.
- **National Weather Service: go by the event's number.** Most warnings carry a code (VTEC) with a number that stays the same over the event's life, such as `KGJT.WS.W.0012`. The numbers start again each year, so a warning told gets a record of its number, its severity and the year of the earliest message known about the event. A message is old news when that year has a record of its event at the same or a higher severity. An update after New Year may no longer name a message from before it, so the number also gets a record on each day the warning holds, and an update is old news when there is one of that day or the day before. The code marks an event's first message, which never goes by the day. A message whose codes only end a warning (cancelled, expired or replaced by another kind) is left out.
- **Without a number, follow the messages.** An update names the messages it replaces ([ADR-0226](0226-nws-warnings-share-the-canadian-alert-type.md)). Every message seen gets a record with its event name and severity, whether it was told or not. A message is old news when one it replaces has a record under the same name at the same or a higher severity.
- **Environment Canada: go by kind and day.** Its messages have no link to each other. A warning's kind and colour get a record on each day it holds. An update is old news when the same kind has a record of that day or the day before at the same or a higher colour. A message marked "issued" (new) is named by its publish time instead and always told, so a second storm's warning is told, also at a lower colour.
- **The kind** is Environment Canada's code (`alert_code`), and the colour its `risk_colour_en`. Where a field is missing, both come from the title: `orange warning - snowfall`. The two names are from memory, since the build could not reach the service.

## Consequences

- A person can get both "24-hour snow 4 to 8 in" in the morning summary (the likely range) and "2 to 9 in" in the alert (every model).
- A Canadian warning lowered in a message marked "issued" is told again at its lower colour. A storm nobody hears of would be worse.
- If the check doesn't run for more than a day, a Canadian warning that still holds is told a second time.
- In Canada a new warning first seen as an update within a day of another of its kind is missed ([R-MEDI-589](../../security/risks/R-MEDI-589.md)).
- If the check doesn't run for more than a day around New Year, a US warning that still holds can be told a second time.
- One more document read for each snow alert that is due, up to 15 for each new US warning, and one small record for each day a warning holds.

## Options not taken

- **The average.** It matches the pages' main number, but models of 2, 2, 3, 3 and 20 in average 6.
- **Steps instead of the inches told** (6, 9, 13.5 in). It needs no stored number, but going from 8.9 to 9 in would send a second alert.
- **Only the messages an update names.** Nothing is checked in an area's quiet hours, from 21:00 to 06:00. A warning can be replaced several times before the next check, and it isn't known whether the newest message still names the one that was told.
- **A hash of the warning's name and end time.** An extension changes the end time, so it would be told again.
