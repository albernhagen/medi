# Right now

The forecast page shows one line of current conditions under its heading (MEDI-299). Andy's original notes asked for current conditions, and nothing on the page showed them. The plan is `docs/product/redesign.md`, "Forecast page", item 2.

One in, one out: no screen, route or setting is added. The line uses the forecast the page already has and the existing `GET /snow/stations` route, and replaces nothing.

## Product

- Example: "Right now: 19°F, feels like 8°. Wind 12 mph from the southwest, gusts 24. Cloudy. 43″ on the ground at Red Mountain Pass SNOTEL, 1″ new in 24 hours."
- It sits between the heading's facts line and the warnings, with a 1 px rule above and below.
- The hour is the one `now` falls in, in the forecast's own hours. If the forecast has no hour for now (its data is old, or starts later), the line is not shown.
- Temperature, wind and gusts are the middle of the models in consensus at that hour. The wind direction is their mean direction, named as one of eight compass points. Feels-like and the sky come from the point's own series (`conditions.apparentTemperature` and `conditions.weatherCode`).
- The sky word comes from the WMO weather code: Clear, Mostly clear, Partly cloudy, Cloudy, Foggy, Drizzle, Rain, Freezing rain, Rain showers, Snow, Snow showers, Thunderstorms. A code Medi doesn't know has no sky word.
- A missing value drops only its phrase. With no wind speed, a gust reads "Gusts 24 mph". With no value at all for the hour, the line is not shown.
- The station sentence is the nearest SNOTEL station's snow depth and 24-hour new snow, rounded to whole inches and written with the inch mark and no space (43″, never "43 in"), by the shared formatter in `lib/units.ts`; screen readers hear "43 inches" because the sentence renders through `Measure`. With only one of the two it names just that one. It shows only when the reading is from today or yesterday on the point's calendar: the API keeps a station up to 3 days behind, and an older reading is left out because the line says "Right now". It is asked only for a US point and streams in after the weather part: while it loads, or if it fails, or when no station is in range, the line shows without it.
- Text wraps at any width; a 360 px phone shows it over several lines with no sideways scroll.

## Architecture

- `apps/web/app/forecast/right-now.ts` (no React, no clock): `currentHour`, `conditionsNow`, `weatherSentences`, `rightNowText` and `stationSentence` hold the rules. `nearestReading` takes the nearest SNOTEL station (never a British Columbia one, which the line would call SNOTEL) from the page's one stations answer (`nearby.ts`, MEDI-306). Tested in `right-now.test.ts`.
- `apps/web/app/forecast/right-now-view.tsx`: `RightNow` draws the paragraph; `StationSentenceSlot` streams the station sentence into it under a `Suspense` with no fallback.
- `apps/web/app/forecast/view.ts` builds the weather text into the view; `forecast-screen.tsx` places the line; `page.tsx` starts the stations call, shared with the [station table](nearby-stations-and-places.md), with the other streamed calls; `load.ts` has `loadNearbyStations`.
- `apps/web/lib/medi-api-client.ts`: `getNearbyStations` calls `GET /snow/stations` and checks every station (`toNearbyStations`). A failure or an unreadable answer is `{ ok: false }`; an empty list is no station. It also keeps `conditions.apparentTemperature` when the API sends it; a feels-like series it can't read is left out and the forecast still shows.
- Adds one API call per US page load, to a route the API caches (stations for 24 hours, readings for 1 hour). It makes no Open-Meteo call.
