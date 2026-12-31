# Snow and weather warning alerts

Medi tells a person, by email or phone, when enough snow is forecast at a saved area for the next 24 hours, or when a weather warning covers it (MEDI-589, [ADR-0335](../architecture/adr/0335-snow-and-weather-warning-alerts.md)). People choose both on the [Alerts page](notifications-page.md); both start off. They are two more rules of the [alert check](avalanche-alerts.md), which decides when it runs, quiet hours, grouping, the daily caps, the invite check and that each alert goes once. Security: [snow-and-weather-alerts.md](../security/snow-and-weather-alerts.md).

One in, one out: adds two rules, and no screen, store, route or setting. It takes the Alerts page's line that these alerts are coming.

## Product

```text
Red Mountain Pass
Snow in the next 24 hours: 2 to 9 in, most models near 6.
Weather warning: Winter Storm Warning, from Wed Dec 30, 5:00 PM MST until Fri Jan 1, 5:00 AM MST. From the National Weather Service.
```

**Snow** (`snow`)

- It goes when the middle model reaches the person's amount, to the tenth of an inch. The message gives the lowest and the highest model, so one high model shows in the range but doesn't set the alert off.
- The snow is what the [area glance](area-glance.md) and the daily email show for the next 24 hours, at the area's default elevation. They show the likely range (the middle half of the models) and the average, so the numbers differ a little from this alert's.
- Once per area and local date. That day it goes again only when the middle has grown by half or more since the last alert: from 6 to 9 in, for example.
- It works with the area's daily email off too. The digest run gets and saves a forecast for every area with this alert on, right after its emails and before the alert check.
- No alert when no forecast under 12 hours old is saved, or when fewer than 3 models cover the 24 hours, since the highest would then decide.
- "Middle of the models" and "by half" are starting values, set in `weather.go`.

**Weather warning** (`weatherWarning`)

- The National Weather Service's warnings in the US and Environment Canada's in Canada, also one that starts later. Watches, advisories and statements are not warnings. Avalanche warnings have their own alert.
- Once per warning. An update that extends, rewords or lowers it is not told. One that raises its level is: the severity in the US (minor to extreme), the colour in Canada (yellow, orange, red).
- In the US, a message that only cancels a warning, or says that it has run out or was replaced by another kind, is not told.
- A warning under another name, such as a Blizzard Warning in place of a Winter Storm Warning, is another warning.
- The message has the source's title for it, the times and who it is from, and never its text. The area's page in Medi has that for Canada, and the daily email for both.
- In Canada, a second storm's warning of the same kind within a day of the first is told, also at a lower colour, only if a check runs while Environment Canada still marks it as new. After that Medi takes it for the first one.
- In Canada, a lowering that Environment Canada marks as new is told as well: Medi can't tell it from a second, weaker storm.

A read that fails sends nothing of its kind, is logged and counts as failed. The other alerts for the area still go. An email credits Open-Meteo and Environment Canada, as the daily email does.

## Limits

- No Open-Meteo or Claude call in the check.
- The digest run's step before it asks Open-Meteo only for a point with no forecast saved in the last 3 hours. It shares the emails' 60 points a run and the digest's 1,500 weighted calls a day ([budget](open-meteo-call-budget.md)), and stops after a minute. A point it can't get is logged, and the next run tries again.
- A point's warnings are read once a check, and at most every 5 minutes, with one call. Once reads that failed or took a second or more add up to 20 seconds, that check asks the weather services no more, so one that hangs doesn't hold back avalanche alerts. Quick answers don't count, however many areas there are. The clients stop at 20,000 (US) and 14,000 (Canada) alert requests a UTC day.
- At most 10 snow alerts for one area, route and day. The growth by half allows fewer in practice.

## Architecture

All in `apps/api`:

- `internal/alerts/alertcheck/weather.go`: `DueSnow` and `DueWeatherWarnings`, pure functions. How a warning is told apart from its updates is in [ADR-0335](../architecture/adr/0335-snow-and-weather-warning-alerts.md). `run.grown` in `alertcheck.go` compares the snow with what the day's last record holds.
- `internal/alerts/alertjob`: `savedSnow` reads the saved forecast; `warnings.go` asks the country's weather service and keeps its warnings.
- `cmd/digest/snowforecasts.go`: saves the forecasts the snow alert reads.
- `internal/weather`: `SnowRange.Median`; `Event` on a US alert (the event's number, whether the message is its first or only ends it, and since when it is known); `CanadianAlertService`, Environment Canada's alerts without the town forecast, from the same cache code; and `Kind`, `Colour` and `Level` on an alert.

Tests: `alertcheck/weather_check_test.go` (both rules, step by step over days), `alertjob/warnings_test.go` (each country's sample answer), `alertjob_test.go` (the whole check), `cmd/digest/snowforecasts_test.go` (a forecast is saved with the daily email off), `cmd/alerts/main_test.go` (which hosts it asks).
