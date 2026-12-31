# Right now

Overview shows current conditions as four readings in a row (MEDI-299, MEDI-707). Andy's original notes asked for current conditions, and nothing on the page showed them. At first they were one line. The plan is `docs/product/redesign.md`, "Forecast page", item 2.

One in, one out: no screen, route or setting is added. The readings use the forecast the page already has and the existing `GET /snow/stations` route, and replaces nothing.

## Product

- The readings, left to right, two by two at 700 px and narrower. Each is a quiet label, a large value and one quiet line:

  | Label              | Value  | Quiet line                                  |
  | ------------------ | ------ | ------------------------------------------- |
  | Temperature        | 19°F   | Feels like 8°                               |
  | Wind               | 12 mph | From the southwest, gusts 24 mph            |
  | Sky                | Cloudy | Visibility 10 mi or more                    |
  | Snow on the ground | 43″    | 1″ new in 24 hours, snowpack 124% of normal |

- They sit under the warning lines and above the danger.
- The hour is the one `now` falls in, in the forecast's own hours. If the forecast has no hour for now (its data is old, or starts later), the weather's readings are not shown.
- Temperature, wind and gusts are the middle of the models in consensus at that hour. The wind direction is their mean direction, named as one of eight compass points. Feels-like, the sky and visibility come from the point's own series.
- The sky word comes from the WMO weather code: Clear, Mostly clear, Partly cloudy, Cloudy, Foggy, Drizzle, Rain, Freezing rain, Rain showers, Snow, Snow showers, Thunderstorms. A code Medi doesn't know has no reading.
- A missing value drops only its phrase, and a reading with no value is left out, never a dash. With no temperature, "Feels like" is the label; with no wind speed, "Gusts"; with no depth, "New snow in 24 hours".
- The snow is the nearest SNOTEL station's, in whole inches; screen readers hear "43 inches". It shows only when the reading is from today or yesterday on the point's calendar, because the API keeps a station up to 3 days behind. It is asked only for a US point and streams in after the weather's readings; if it fails, or no station is in range, they show without it. The station's name and distance are in the Snowpack view.
- One line under the readings says when they are from ([forecast freshness](forecast-freshness.md), MEDI-756): "Snow on the ground from Thu, Dec 31, 1:00 AM MST (8 hours ago)" when the station's reading shows, else the weather forecast's time. With the station's, the other readings' time is the header's.
- The percent of normal is of the water in the snow, not its depth, so the line says "snowpack". It is the season answer's, from the nearest station with a normal, which may be another station.

## Architecture

- `apps/web/app/forecast/right-now.ts` (no React, no clock): `currentHour`, `conditionsNow`, `weatherReadings` and `snowReading` hold the rules. `nearestReading` takes the nearest SNOTEL station (never a British Columbia one, whose licence asks for a credit) from the page's one stations answer (`nearby.ts`, MEDI-306). Tested in `right-now.test.ts`.
- `apps/web/app/forecast/right-now-view.tsx`: `RightNow` draws the row; `SnowReadingSlot` streams the snow into it under a `Suspense` with no fallback. `ReadingsTime` streams in the line under it, with the forecast's time until the station answers.
- `apps/web/app/forecast/view.ts` builds the weather's readings into the view; `forecast-screen.tsx` places the row; `page.tsx` starts the stations call, shared with the [station table](nearby-stations-and-places.md), with the other streamed calls; `load.ts` has `loadNearbyStations`.
- `apps/web/lib/medi-api-client.ts`: `getNearbyStations` calls `GET /snow/stations` and checks every station (`toNearbyStations`). A failure or an unreadable answer is `{ ok: false }`; an empty list is no station. It also keeps `conditions.apparentTemperature` when the API sends it; a feels-like series it can't read is left out and the forecast still shows.
- Adds one API call per US page load, to a route the API caches (stations for 24 hours, readings for 1 hour). It makes no Open-Meteo call.
