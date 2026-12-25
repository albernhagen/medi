# Town forecast and alerts on a Canadian point's page

For a Canadian point, `/forecast` shows Environment Canada's forecast for the nearest town, any weather alerts that cover the point and a link to Avalanche Canada's Mountain Weather Forecast (MEDI-120). The Next.js server gets them from the API's [`GET /weather/town-forecast`](town-forecast.md). A US point's page keeps the [NWS discussion](live-discussion.md) and never calls this route.

One in, one out: nothing is replaced. The town forecast takes the place the discussion has on a US page; no screen, setting, store or endpoint is added.

## Product

- **Weather alerts** sit between the page's heading and the snow field, because they are warnings. Each shows its type ("Warning"), its name as Environment Canada wrote it ("snowfall warning"), the areas it covers, its expiry time and issue time in the point's time zone, and its full text with its line breaks. They are in ink on the ground colour, never in an avalanche danger colour (`design.md`, Colour). Warnings come first, as the API sends them.
- With no alert for the point, the page shows nothing about alerts. A failed alert lookup says "Medi couldn't check Environment Canada for weather alerts at this point, so there may be alerts it can't show. Check weather.gc.ca before you go.", linked to https://weather.gc.ca. It never looks like "no alerts".
- **Town forecast** sits between the snow by model table and the footer, where a US page has the discussion. Its heading is "Town forecast", never a discussion. Under it: the town's name and its distance from the point in miles ("Revelstoke, 32 miles from the point"), then "A valley forecast for the town, not the forecast for the point. Word for word from Environment Canada, in its metric units.", the issue time and a link to the original on weather.gc.ca. Each period follows under its own heading ("Tonight", with "Thursday night" under it), in the discussion's layout.
- A line under the section links to Avalanche Canada's Mountain Weather Forecast, which has no API.
- Every quoted word is shown unchanged, in metric units, as plain text. Markup in it shows as text.
- **Sources** gains "Data Source: Environment and Climate Change Canada (licence): the town forecast and weather alerts, quoted unchanged.", with "licence" linked to the licence, whenever the page shows Environment Canada text. Nothing claims official status.
- The navigation's Discussion item opens the town forecast section, which has the discussion's id (`#discussion`).
- At 360 px nothing scrolls sideways: a long word or link in the quoted text breaks onto the next line, and the periods go to one column on phones.

### When there is no town forecast or alert answer

| Case                                      | What the page shows                                                                                                                                           |
| ----------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Environment Canada slow                   | "Checking Environment Canada for weather alerts." above the field and "Loading the town forecast from Environment Canada." in the section, at most 15 seconds |
| Town forecast failed, alerts worked       | "The Environment Canada town forecast didn't load", with a link to weather.gc.ca, and the alerts                                                              |
| No town within the API's search           | "Environment Canada has no town forecast within about 205 miles (330 km) of this point.", and the alerts                                                      |
| Alert lookup failed, town forecast worked | The alerts' failure line and the town forecast                                                                                                                |
| Both failed, timed out or unreadable      | Both failure messages; the weather forecast still shows, and Sources has no Environment Canada line                                                           |
| The API says the point isn't in Canada    | No section and no alerts                                                                                                                                      |
| The weather forecast failed               | No section and no alerts: without the forecast the page can't tell a Canadian point from a US one                                                             |

## Architecture

- `app/forecast/page.tsx` (entry point) awaits the forecast, then, only when the forecast's country code is `CA`, starts `loadTownForecast` (`load.ts`) without waiting for it. Three React `Suspense` boundaries wait on that one call: the alerts (`AlertsSlot`), the town forecast (`TownForecastSlot`, in the discussion's place) and the Sources line (`TownSourceSlot`), all in `town.tsx`. A slow or failed call never holds up or hides the forecast. The NWS discussion call still starts at once for every point, as before; a Canadian page just doesn't show it.
- `lib/medi-api-client.ts` (adapter) `getTownForecast` calls the route with its own 15-second timeout. `toApiTownForecast` reads each part on its own, so an odd town part counts as a failed town forecast and never hides the alerts, and the other way round. The town needs a name, a distance of 0 or more, a valid issue time, 1 to 40 periods and an https link on weather.gc.ca. Alerts need every item readable, at most 50; one odd alert makes the whole list unknown, so an alert is never dropped unseen. Every text is at most 50,000 characters. The Mountain Weather Forecast link is kept only on https://www.avalanche.ca. 404 `not_covered` is "not covered"; 502 and anything else is "unavailable".
- `app/forecast/town-forecast.ts` (domain, no React): the port (`TownForecastSource`), `isCanadian`, `lookUpTownForecast` (no call unless the forecast is ready and Canadian), `townShown`, `alertsShown`, `milesText` and `alertTypeLabel`. The credit line and licence link are fixed constants here, so text from the API never stands in for them.
- `forecast-screen.tsx` takes `alerts` (above the field) and `sources` (inside the Sources list) next to `discussion`. `globals.css` adds `.quoted-text` (line breaks kept, long words broken), `.alerts`, `.alert-list` and `.alert`.
- Tests: `town-forecast.test.ts` (the domain), `lib/weather-forecast-client.test.ts` (the adapter and its checks), `page.test.tsx` (the whole page for a Canadian point: forecast, alerts, each failure, a slow answer, a US point that never calls the route, the credit and the CSS for 360 px).
- Security: [town forecast](../security/town-forecast.md), section On the web page.
