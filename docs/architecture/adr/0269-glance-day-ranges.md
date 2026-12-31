---
title: The glance sends three local days of temperature, sky, wind and freezing level as likely ranges
status: proposed
date: 2026-12-31
---

# ADR-0269: The glance sends three local days of temperature, sky, wind and freezing level as likely ranges

Adds to [ADR-0132](0132-area-glance-reads-the-saved-forecast.md) (the glance, one saved area's conditions for the Areas page, reads the saved full forecast). For these days only, it replaces how [ADR-0249](0249-clock-change-days-count-with-24-hours.md) picks a day's hours, and its line that the weather service no longer works out the high and low.

## Context

The Areas table shows snow and avalanche danger, but no temperature, sky or wind. Andy wants those too, read the same way as the snow: an average and the range most models fall in (MEDI-640). The glance's old peak gust, high and low were single numbers, and the gust had no time.

Two things were not settled by the code. Open-Meteo's weather code is for the point, not for each model, and comes in the conditions request, which the glance never makes. And a day the clocks change has 23 or 25 hours, while the answer's rows are labelled at one UTC offset, 24 to a date.

## Decision

- **Shape.** `weather.days` on `GET /areas/{id}/glance` holds today, tomorrow and the day after, at the area's default elevation. A value no model has is left out of its day.
- **Average and likely range.** Temperature, gust, wind and freezing level use the snow periods' rule: the mean, and the 25th and 75th percentile, or the lowest and highest with fewer than 4 models. The forecast page keeps the median for temperature and wind, so its number can differ a little from the table's.
- **Which models.** Those in consensus. Each value leaves out only the models that lack an hour that value needs, so a model with no gusts still counts for temperature.
- **Daytime is 06:00 to 18:00**, as on the forecast page's day cards. Wind, sky and freezing level are for the daytime. High, low and gust are for the whole day.
- **Gust.** Its hour is when the average across the models is highest, and its direction is the models' mean direction then. The number is the average of each model's own peak, so it can be above the average gust in that hour.
- **Sky.** Each model's word comes from its own cloud cover, rain and snow, in the day cards' words and by their rule. The day's word is the one most models have, sent with how many agree. The more unsettled word wins a tie.
- **Hours.** Each row is read at the answer's own UTC offset (`utc_offset_seconds`) and then put on the area's local date. A 25-hour day has 25 rows and a 23-hour day 23. An answer fetched on a 25-hour day after its clock change starts one hour into that day, so its 24 rows count.

## Consequences

- No new Open-Meteo call or variable.
- The table's sky word can differ from the forecast page's, which reads the point's weather code and counts rain and snow at night too.
- In the days just after a clock change, the glance's days follow the local clock while the forecast page's rows are up to an hour off, as ADR-0249 left them. The snow windows and `freezingToday` don't change.
- This relies on Open-Meteo labelling a whole answer at one offset, read from its format and not from a recorded answer. If it labelled hours by the local clock, the glance's 23-hour day would go blank and the days after a change would be an hour off.

## Alternatives considered

- **Keep 24 rows to a date, as ADR-0249 does.** Simpler, but on a clock change day one hour belongs to the wrong day.
- **Use the point's weather code for the sky.** It needs a second request, and one code can't say how many models agree.
- **Keep the median as the main number.** Two rules in one table would be harder to read than one.
