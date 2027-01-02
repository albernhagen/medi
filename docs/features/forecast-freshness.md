# Forecast freshness

The area page says when each forecast on it is from and how old that is (MEDI-756). Before, the top bar had "Forecast as of" with the forecast's time and the header had "Updated 9:17 AM", when the page was loaded, so an old forecast could look new. Other sources gave a time in some views only.

One in, one out: the header's line replaces both of those times. No setting, store or endpoint is added; `GET /snow/stations` gains one field, `readingAt`.

## Product

- **One form everywhere:** what it is, its date and time in the area's time zone, then its age: "Weather forecast from Thu, Dec 31, 2:17 AM MST (3 hours ago)". Always a date, never a time alone.
- **The avalanche forecast also says its day** (MEDI-781), on Overview and in the Avalanche view's danger section: "Avalanche forecast for today, issued Wed, Dec 30, 4:30 PM MST (13 hours ago), expires …", "Avalanche forecast for tomorrow, issued …" or "Yesterday's avalanche forecast, still in force, issued …". One for several days that ends this morning is older than yesterday's: "Avalanche forecast still in force, issued …". Past its expiry the line is "Old: Issued …" again. With no issue time there is no line. The daily email has the same facts in [its own words](daily-digest.md#freshness-lines), with no ages.
- **Age:** "just now" in the first minute, minutes under an hour, hours under two days, then days. It moves on while the page is open.
- **Old:** past its limit a line is in ink and starts with "Old:".

| Source                                       | Old after                                                                       |
| -------------------------------------------- | ------------------------------------------------------------------------------- |
| Weather forecast, ensemble chances           | 6 hours                                                                         |
| Avalanche forecast, CAIC Regional Discussion | Its own expiry time; once reloaded, "No new avalanche forecast since …" instead |
| Weather office's text, town forecast         | 24 hours                                                                        |
| SNOTEL station's reading                     | 30 hours                                                                        |
| British Columbia snow station's reading      | 6 hours                                                                         |
| NOAA's snow analysis, in Maps                | 36 hours                                                                        |
| AI summary                                   | 24 hours                                                                        |
| Chris Tomer's video                          | 36 hours                                                                        |
| Reported avalanches, by source               | 26 hours                                                                        |

- **Where:**
  - Header, every view: the weather forecast. Refresh brings in the new forecast's time. When the forecast didn't load, the header says "Tried" and the time instead ([refresh-page-data.md](refresh-page-data.md)).
  - Overview: the avalanche forecast's issue and expiry times, the ["right now" readings](right-now.md) and the AI summary.
  - Discussion and Tomer: the weather office's text (or the town forecast) and Chris Tomer's video.
  - Charts: the weather forecast under "Hour by hour" and "Snow by model". The ensemble chances have a line of their own when Medi got them more than an hour before or after the forecast.
  - Avalanche: the danger, the center's text and CAIC's Regional Discussion, and when each source of the [recent reports](avalanche-activity.md) was last read. The Areas map's Avalanches layer has the same lines, in the viewer's time zone.
  - Maps: the time NOAA's snow analysis is for.
  - Snowpack: each station's latest reading, and the date of the newest value on the season chart. That value comes with a day and no time, so it has no age.
- **"Weather forecast from"** is when Medi got the data from Open-Meteo. Open-Meteo doesn't say when each model ran.
- **SNOTEL stations** (the USDA's automatic snow stations) give one reading a day, at midnight in their own time zone, about 1 AM in Colorado. Their limit is 30 hours, so a line says "Old:" only when the next day's reading is about 6 hours late (MEDI-804). British Columbia's stations keep 6 hours.
- **Without JavaScript** each line has its date and time and no age.

To check it: open an area, set the computer's clock 7 hours ahead, and switch to another tab and back. Without a connection the header's line turns to ink and starts with "Old:"; with one, the page also loads new data.

## Architecture

- `apps/web/app/forecast/freshness.ts` (no React, no clock): `dated` writes a source's time and works out when it is old, from the one table of limits, `OLD_AFTER_HOURS`. `ageText` words the age. `chancesTime` decides whether the chances need a line.
- `freshness-line.tsx`: a client component. The server writes the words of the time; the browser adds the age and "Old:" from its own clock after the first render ([ADR-0296](../architecture/adr/0296-the-area-pages-header-shows-the-forecasts-time.md)). Styles in `freshness.css`.
- `time-text.ts`: `formatTime` and `knownZone`, apart from `view.ts` so the browser doesn't load the whole view for them.
- The API's `readingAt` is in [snow-stations.md](snow-stations.md). With an API that doesn't send it, a station's row shows its reading's day alone.
- Tests: `freshness.test.ts` (limits, ages), `freshness-line.test.tsx` (the server's line, an expiry on an open page), `area-head.test.tsx` (Refresh, "Old:"), `overview-page.test.tsx` (each view's lines), `probability-view.test.tsx` (the chances).
