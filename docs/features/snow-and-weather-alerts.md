# Snow and weather warning alerts

Medi tells a person, by email or phone, when enough snow is forecast at an area or when a weather warning covers it (MEDI-589, [ADR-0344](../architecture/adr/0344-snow-and-weather-warning-alerts.md)). They are two more rules in the [alert check](avalanche-alerts.md), which has the quiet hours, caps, grouping, invite check and how to run it. People choose both on the [Alerts page](notifications-page.md); both are off until they do. Security: [avalanche-alerts.md](../security/avalanche-alerts.md).

One in, one out: adds no screen, store, route or setting. It takes the Alerts page's line that these alerts are coming.

## Product

**Snow** (`snow`, at least 1 to 36 inches, 6 by default) goes when the middle of the models' next 24 hours of snow reaches the person's amount. One high model alone doesn't set it off: of only two models, both must reach it. The alert gives the lowest and highest model too, and with only two models it gives just that range:

```text
Alta
Snow in the next 24 hours: 2 to 9 in, most models near 6.
```

- The numbers are those of the [area glance](area-glance.md) and the daily email, at the area's default elevation. The range is wider than the "likely" one they show, which leaves out the lowest and highest quarter of the models.
- Once for each area and local date. Again that day only when the middle is at least one and a half times what the last alert told: after 4.2 in, from 6.3 in.
- It comes from the forecast already saved in Firestore, never from a call to Open-Meteo. The daily email saves one each morning, and so does opening an area. Without one from the last 12 hours there is no snow alert, so on a day when nobody opens the area the alert stops in the evening.
- The amount and the "half more" rule are Claude's starting point, not Andy's.

**Weather warning** (`weatherWarning`) goes for a [National Weather Service warning](us-weather-warnings.md) in the US and an [Environment Canada](town-forecast.md) one in Canada. Watches, advisories and statements are not warnings. An avalanche warning is left out: it has [its own alert](avalanche-alerts.md).

```text
Red Mountain Pass
Winter Storm Warning from Wed Dec 30, 5:00 PM MST until Fri Jan 1, 5:00 AM MST. Severity: severe. Issued by NWS Grand Junction CO.
```

- Once for each warning and area. An update that only extends or rewords it is not told. One with a higher level is: a higher NWS severity, or a worse Environment Canada colour (yellow, orange, red).
- The words are the warning's name, its times, its level and who issued it. Its text is not sent.

The email credits Open-Meteo and Environment Canada when it has something of theirs.

## Limits

- **A US update** is told again if none of the earlier messages it names was seen. NWS lists them all, so this needs a gap of several messages.
- **Environment Canada links no messages.** Medi goes by its word for each area: `issued` is new, `continued` is an update. An update is old news when a warning of the same kind held that day or the day before. So a second warning of the same kind is missed when it is issued and updated within one night, less than two days after a first one. The daily email and the area's page still show it.
- **A source that fails** sends nothing and is logged; the other alerts still go. After 3 failed requests for one country's warnings the check asks that source no more, so that slow answers don't use up its 4 minutes.
- Outside the US and Canada there are no weather warnings, and nobody is asked.

## Architecture

All in `apps/api`:

- `internal/alerts/alertcheck/rules.go`: `snowfall` and `weatherWarnings`, pure functions that give events to claim. `alertcheck.go`: `due` reads only the sources that an area's choices need; `snowTold` compares the snow with the day's earlier alerts.
- `internal/alerts/firestorealerts`: a snow claim also keeps the snow it told, `snowTenths` ([data.md](../architecture/data.md)).
- `internal/alerts/alertjob`: `savedSnow` reads the saved forecast; `NewWeather` picks the country by time zone and limits failed requests. A failed answer that is kept and given again counts once.
- `internal/weather`: `SnowRange.Median`, `WeatherAlert.Level` and `NewCanadaAlertService`, which reads Environment Canada's alerts without the town forecast's calls.

Tests: `alertcheck/weather_test.go` (both rules, updates, levels, failures), `alertjob_test.go` (the whole check over a saved forecast, with no Open-Meteo or Claude request), `firestorealerts_test.go`, `cmd/alerts/main_test.go` (which hosts are called) and `internal/weather/townforecast_test.go`.
