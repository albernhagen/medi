# Live forecast page

`/forecast?latitude=…&longitude=…` shows today's forecast for that point from every weather model, rendered on the Next.js server from the API's `GET /weather/forecast` (MEDI-88). It replaces the mock screen built on Grand Mesa sample data (MEDI-54, MEDI-80, MEDI-83); the sample now lives on only as a test fixture.

## Product

- Open a forecast from the header's place search ([place search](place-search.md)), an area on the Areas page, or a link. The point stays in the address, so the page works without JavaScript. Try `/forecast?latitude=39.11539&longitude=-107.65840` (Grand Mesa). There is no latitude and longitude form since MEDI-311.
- `/forecast` without a point, which is where the Forecast navigation link goes, opens a forecast (MEDI-645):
  1. The last forecast opened on this device: its point, saved area and chosen elevation. The view, such as Charts, isn't kept, and a place that isn't saved is headed by the name the location lookup gives it, not the one search used.
  2. With none remembered, or when its saved area has been deleted, the first saved area by name.
  3. With neither, "Find a place", which points to the header's search and Use my location.

  Only a forecast that loaded with data is remembered, and only when the saved areas could be read. If they can't be read on `/forecast`, the remembered one opens. Without JavaScript the page shows "Find a place".

- A link whose point is not a plain decimal, or is out of range, shows "This link has no valid point" with the same pointer, and the API is not called.
- The page is seven [views](area-views.md) (MEDI-706, MEDI-757), which say where each section shows. Every view has the [heading](forecast-heading.md) with one quiet line of facts, and Manage or Save. Overview has a line for each warning, the [right now](right-now.md) readings, a short "Avalanche danger" ([avalanche forecast on the page](avalanche-forecast-page.md)) beside "Next storm", the [storm headline](forecast-storm-headline.md) and a saved area's AI summary, two columns above 1000 px, and the [14 days](day-strip.md). Charts has the snow field and the snow by model table. Discussion has "What the weather office says" (for a US point, the NWS discussion, [its own feature](live-discussion.md); for a Canadian point, the town forecast), and Tomer what [Chris Tomer says](tomer-video-summary.md). Avalanche has the danger in full and "What the avalanche center says". The center's and the weather office's words each show their lead text first, then the rest in a native `<details>`: "Read the full forecast", closed, or "Read the full discussion", open. Snowpack has [nearby stations and places](nearby-stations-and-places.md). Every view ends with a footer with the sources, each linked to the page its data came from ([forecast sources](forecast-sources.md)), the point's coordinates, elevation and time zone (an approximate elevation reads "about" with a note naming its source: [elevation fallback](elevation-fallback.md)), and the Open-Meteo credit ("Weather data by Open-Meteo.com", with "CC BY 4.0" linked to the licence). The Light and Dark switch follows, in the [app shell](app-shell.md)'s footer.
- Each streamed part keeps its own loading, empty and error state in its new place. CAIC's Regional Discussion sits inside "Read the full forecast", so it shows once the avalanche forecast has answered; with no center text to show (no zone, a failed call) it shows on its own.
- The quiet line under the heading says when the point's data was fetched: "Weather forecast from Thu, Feb 19, 1:00 PM MST (2 hours ago)" ([forecast freshness](forecast-freshness.md)). When the data is more than 3 hours old, older than the API keeps it while Open-Meteo answers, a line under it says Medi couldn't get a newer one.
- Every time is in the point's own time zone: the hour labels come from the API's local times, and the fetch time is written in the point's zone, never Colorado's.
- The AI summary placeholder is left off. No sample danger rating ever sits beside live weather: a US point's avalanche forecast is live, from its own call ([avalanche forecast on the page](avalanche-forecast-page.md), MEDI-102).

### Models

- The model key, the shading note ("Shading: lowest to highest of NBM, GEM and GFS") and the source line list only the models that came back, never a fixed list. Outside NBM's area, such as White Pass, BC, there is no NBM line, key entry or mention.
- NBM, ECMWF, GEM and GFS keep their colours, lines, dots and readings. AIFS only counts towards the range shading and the middle line, as `design.md` says, so it has no line or key entry.
- When GEM came back, the source line adds: "Where Canada's 2.5 km HRDPS model covers the point, GEM's first 40 hours or so come from it." The models Medi asks for are in [forecast models](forecast-models.md).

### Snow depth

- The snow field has a **Snow depth** row right after Snow total, in both the Models and the Probability view (MEDI-190). It shows how much snow is on the ground, while Snow total shows how much new snow is coming.
- Each named model that sends depth gets its line, dot at the stake, stake card entry and text reading, in whole inches, with lowest-to-highest shading under the lines. The row has no pole and no ensemble bands.
- The scale starts at 0 and reaches a round number at or above the deepest model: at least 10″, then steps of 5, 10, 20, 50 or 100″, so a 200″ pack still fits.
- A model that sends no depth at all is left out of the row: today NBM and AIFS send only nulls. A missing hour is a gap in the line and a dash in the reading, never 0. When no model has depth, the row is left out.
- A quiet line says these are each model's estimate for its grid square, not a measurement, and can be far from the depth at the point.
- It works anywhere Medi has a forecast, Canada included: the depth comes in the same `GET /weather/forecast` answer, in feet, and the page converts it to inches.

### How many days

- **Snow field: 3, 7 or 14 days, the reader's choice** (MEDI-301, [hourly charts](hourly-charts.md)). The page sends every hour of the first 14 days, and the field draws the chosen range's first hours. With no saved choice it is 7 days above 700 px and 3 at 700 px and narrower, where a swipe reaches the other days ([the time axis](hourly-time-axis.md), MEDI-916).
- **Snow by model table: 7 days above 700 px, 5 at 700 px and narrower.** A week of cells and the longest row heading fit the table's column on desktop. On a 360 px phone the content is 328 px wide, which fits five days; the sixth and seventh columns are hidden there, so nothing scrolls sideways. The API returns 16 days, which fit at no width the table gets. Each day's water sits under its snow in the same cell, and a last row gives the average ([water and the snow math](forecast-water-and-snow-math.md)).

### Missing data

- A missing value is a gap in a line or shading and a dash in a reading or table cell, which screen readers hear as "no data". The API marks missing hours as `null` (MEDI-73), so the page no longer guesses at Open-Meteo's zero padding.
- When the API marks a model's day `partial`, the table shows a dash for that day, not the partial sum, and the model sits out that day's range.
- A day no model covers says "No data", not "No snow". AIFS sends no gusts; the gust line is the middle of the models that do.

### When there is no forecast

Each case has its own message, from the shared states (`components/states.tsx`), with the form under it to try another point:

| Case                                          | Message                                                                                                     |
| --------------------------------------------- | ----------------------------------------------------------------------------------------------------------- |
| Point outside the US and Canada (API 404)     | "Medi's weather forecast doesn't cover this point. It covers the US and Canada only."                       |
| Daily Open-Meteo call limit reached (API 503) | "The weather forecast didn't load. Medi has used all of today's weather data calls. Try again tomorrow, …"  |
| API down, slow, misconfigured or unreadable   | "The weather forecast didn't load. Medi couldn't reach the forecast service. Try again in a few minutes, …" |
| API answered but no model has data            | "No forecast data. No weather model has data for this point right now."                                     |

While the server waits for the API, `loading.tsx` shows the loading shapes.

## Architecture

- `/forecast` with no point (MEDI-645): the server can't see what the device remembers, so `page.tsx` reads the saved areas and hands them to `ForecastStart` (`forecast-start.tsx`, a client component). It shows the loading shapes, then replaces the address with the one `startPath` picks, or shows "Find a place". `RememberForecast` (`remember-forecast.tsx`) writes `medi.lastForecast` to localStorage from each forecast shown: latitude, longitude, saved area id and chosen elevation. The rules are in `last-forecast.ts`. When Delete draws the page again with no area, the id stays remembered, so the next visit falls back.
- `app/forecast/page.tsx` (entry point) reads the point from the query string and calls `loadForecast` (`load.ts`), which reads `MEDI_API_URL` and asks the API from the Next.js server. The browser never calls the API ([ADR-0032](../architecture/adr/0032-web-calls-api-from-the-server.md)).
- The page and its title (`generateMetadata`) both call `loadForecast`, which React's `cache` shares within a request, so one page view makes one API call.
- The [avalanche forecast](avalanche-forecast-page.md) and, in the Avalanche view, the [recent reports](avalanche-activity.md) need only the point, so they start together with the forecast (MEDI-945). The other calls for the point wait for its answer, which says the country, the time zone and whether it is covered. A saved area's AI summary waits too, and isn't asked for when the weather failed.
- `lib/medi-api-client.ts` (adapter) calls `GET /weather/forecast` with a 20-second timeout and checks every field it keeps (`toApiForecast`): types, series as long as their times or dates, local time and date formats, and https-only source links. Anything else makes the whole answer "unavailable". 404 `not_covered` and 503 `daily_limit` map to their own failures.
- `forecast.ts` (domain, no React): the API's shape (`ApiForecast`) and the port (`WeatherForecastSource`), `lookUpForecast` (form, failure or forecast), the per-model series (snow depth converted from feet to inches), spreads, snow by day from the API's daily totals and `partial` flags, the model wording and the data age rule. The avalanche rules are in `avalanche-forecast.ts` ([avalanche-forecast-page.md](avalanche-forecast-page.md)); the NWS discussion rules are described in [live-discussion.md](live-discussion.md).
- `view.ts` builds what the page shows: the 5-day field, the 7-day table, the named models, and times in the point's zone (an unknown zone falls back to UTC).
- `forecast-screen.tsx` renders each state; `stake.ts`, `chart-geometry.ts` and `charts.tsx` draw the snow field, with the snow depth row's readings and scale in `stake.ts` ([ADR-0041](../architecture/adr/0041-forecast-charts-in-plain-svg-with-a-snow-stake.md)).
- Tests: `forecast.test.ts`, `stake.test.ts` and `view.test.ts` (domain), `page.test.tsx` (the screen in each state, partial days, fewer models, another time zone, the credit, the phone table rule), `lib/weather-forecast-client.test.ts` (the adapter), `last-forecast.test.ts` and `forecast-start.test.tsx` (where `/forecast` goes and what is remembered). `sample.ts` turns the committed sample into the API's shape so the rules are tested on real numbers.

### The test fixture

`app/forecast/sample-forecast.json` holds the first 120 hours (19 to 23 February 2026) of eight hourly fields for seven models, plus snow depth for the five models Medi still asks for (MEDI-190), from `apps/api/internal/weather/testdata/openmeteo_forecast_response.json`, the CAIC forecast from `apps/api/internal/avalanche/testdata/nac_forecast_response.json` and the whole `productText` of `nws_afd_response.json`. It was recorded before Medi dropped GraphCast and NAM (MEDI-74); `sampleForecast()` in `sample.ts` reads only the five models Medi still asks for and turns their hours into the API's shape: Mountain Time offsets, a model's zero padding after its run marked `null`, and daily totals with `partial` set the way the API sets them. `withRunEnding` cuts one model's run short and `withoutModels` drops models, so tests cover a short run and a point outside NBM's area.
