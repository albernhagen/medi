# Weather forecast

The weather and location services in `apps/api`, and the routes the forecast page reads.

## Outside calls and caches

The API's weather service reaches Open-Meteo only through caching clients that reuse a point's answer for 3 hours (ensembles 6) from memory, then from answers saved in Firestore (`openMeteoAnswers`, shared with the digest), and stop at a daily cap of weighted calls counted in Firestore (`apiOpenMeteoCalls`) ([ADR-0048](../adr/0048-open-meteo-cache-and-daily-call-cap.md), [ADR-0115](../adr/0115-open-meteo-answers-and-daily-count-in-firestore.md), [feature](../../features/open-meteo-call-budget.md)).

Claude's weather tools read the same caches and spend from a share of their own, a quarter of the cap, counted in `mcpOpenMeteoCalls` ([ADR-0365](../adr/0365-claude-has-one-share-of-the-open-meteo-cap.md), [feature](../../features/claude-weather-tools.md)).

The API's location service asks USGS for a point's elevation (8 second timeout); when USGS fails for a US or Canadian point it falls back to Open-Meteo's elevation model behind the same service, spending from the same daily budget, and the point says which source it used ([ADR-0061](../adr/0061-open-meteo-elevation-fallback.md), [feature](../../features/elevation-fallback.md)).

## Forecast and probabilities

`GET /weather/forecast` is the API's entry point over the location and weather services: it looks up the point, then returns every model's hourly and daily forecast in its own response types ([feature](../../features/weather-forecast-api.md)).

`GET /weather/probabilities` does the same over Open-Meteo's ensemble host: it makes two requests at once (the models that send gusts, and the models that don't), anchors each member's daily water to the ensemble's parent single model ([ADR-0330](../adr/0330-ensemble-members-anchored-to-their-parent-model.md)), totals each member of the GFS, ECMWF, GEM, ECMWF AI and GFS AI ensembles, then returns percentiles per hour (snow, water, gusts and temperature) and chances per day for 14 days, each model weighted equally. When one request fails, the other's models still answer.

Its ensemble caching client shares the forecast's cache rules and the same daily budget, so both hosts draw on one cap ([ADR-0052](../adr/0052-ensemble-probabilities.md), [ADR-0130](../adr/0130-five-ensembles-in-two-requests-for-14-days.md), [ADR-0341](../adr/0341-ensemble-temperature-on-both-requests.md), [feature](../../features/weather-probabilities.md)).

## Snow from water

Open-Meteo's snowfall assumes 7 inches of snow per inch of water for every model but NBM, so one pure function in `internal/weather` (`snowratio.go`) turns each model's water into snow depth at an hourly snow ratio, from NBM's own ratio in a cold, wet 6-hour block or else the models' median temperature and one model's wind and temperature about 400 m above the point. Those come from a third, small request the forecast's caching client makes beside the conditions ([ADR-0278](../adr/0278-fitted-fallback-snow-ratio.md)). The forecast, the dashboard line and the probabilities all use it; the probability service takes the ratios from the point's forecast through the weather service and the shared forecast cache ([ADR-0109](../adr/0109-snow-depth-from-model-water-and-snow-ratio.md)).

`GET /weather/forecast` also reads the point's stored station fit through the `StationFits` port in `internal/weather` and returns each model's water times its factor, and the snow it makes at the same ratio, beside the raw values; `GET /weather/probabilities` reads the same port and returns each day's snow chances again with each anchored ensemble member's water multiplied by its parent model's factor ([ADR-0219](../adr/0219-terrain-adjusted-snow-chances.md), [feature](../../features/ensemble-terrain-correction.md)); until a fit store exists the port's only adapter, `NoStationFits`, has none ([ADR-0183](../adr/0183-adjusted-water-in-the-forecast-answer.md)).

With `elevationFeet`, both routes work the answer out at another elevation from the stored forecast and ensembles at the point's own, shifting temperature and changing the rain or snow split, the ratio and the snowfall for it, with no Open-Meteo call for the other elevation; a saved area holds up to three elevations on its Firestore document ([ADR-0161](../adr/0161-derived-elevation-forecast.md), [ADR-0317](../adr/0317-another-elevation-starts-from-the-places-own-snow.md), [feature](../../features/area-elevations.md)).

## Canadian town forecast

`GET /weather/town-forecast` is the Canadian counterpart of `GET /weather/discussion`: for a point whose offline time zone is Canadian, it returns Environment Canada's nearest town forecast and the alerts whose area holds the point, each with its own status and cache, plus a link to Avalanche Canada's Mountain Weather Forecast ([ADR-0053](../adr/0053-environment-canada-town-forecast.md), [feature](../../features/town-forecast.md)).

For a Canadian point, `/forecast` calls `GET /weather/town-forecast` once the forecast is in, in every view, because the answer says if there is a Discussion tab ([ADR-0315](../adr/0315-forecasters-have-their-own-area-page-tabs.md)). It streams the alerts into Overview and Avalanche, and shows the town forecast in Discussion, where a US point has the NWS discussion. It also asks when a failed forecast leaves the country unknown and NWS doesn't cover the point, so a warning still shows ([feature](../../features/town-forecast-page.md)).

## US weather warnings

`GET /weather/alerts` returns the National Weather Service warnings and watches in force at a US point, in the same alert shape as the Canadian ones ([ADR-0226](../adr/0226-nws-warnings-share-the-canadian-alert-type.md), [feature](../../features/us-weather-warnings.md)); the web portal does not call it yet.
