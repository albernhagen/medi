# Forecast accuracy on the forecast page

A US point's forecast page shows how well each weather model's water forecast has matched the water measured at the nearest SNOTEL station (the USDA's automatic mountain snow stations) over the last 60 days (MEDI-346). It is the "Forecast accuracy" section of the area page's [History view](area-views.md), under "History". Nothing is replaced: no other part of the page says how good a model has been here.

This is the web side only. The Go API does not serve `GET /weather/accuracy` yet; until it does, the page leaves the section out (see Answers). The API's scoring and stored scores are a separate ticket. For a saved area the person's own [notes on the models](model-notes.md) stand directly under it, and take its place while it is switched off. MEDI-345 added the API's scores as `GET /areas/{id}/forecast-scores` (ratio and correlation per model and days ahead, [forecast scores](forecast-scores.md)), a different contract from the one below; wiring this page to it is still to do.

## Product

- Shown only for a point the forecast places in the US, or in British Columbia or Alberta (MEDI-373, [BC forecast scores](bc-forecast-scores.md)). An Alberta point gets one sentence saying Alberta is not covered, with no call. Any other Canadian or unknown point has no section and makes no call.
- A British Columbia station is named with its network ("Mount Abbott, a BC snow station"), and a line under the station line gives the Open Government Licence - British Columbia statement.
- A table with one row per model that has at least 14 scored days in the period: the model, its typical miss a day (the mean absolute gap between forecast and measured water, in inches, two decimals), its lean ("Too much by 0.02 in", "Too little by 0.03 in" or "About right" when the mean gap rounds to 0.00) and its scored days. Smallest typical miss first.
- Above the table, a note says why water is smaller than snow, after two sentences on what the score means: Medi compares each model's water forecast for the point with the water the station measured; the typical miss is the average gap a day, so smaller is better; the lean says whether a model tends to forecast too much or too little.
- One quiet line names the station, its distance and elevation against the point, and the period: "Red Mountain Pass SNOTEL, 0.5 miles away at 11,060 ft, 62 ft below this point, from Oct 30 to Dec 28." It links to the station's page.
- No snow station within 25 miles: one sentence saying there is no station to compare against, and no table.
- No model with 14 scored days, or the API says `not_enough_data`: one sentence saying the station doesn't have enough data yet, and no table.
- The call failed or timed out (15 seconds): one sentence saying the accuracy didn't load. The rest of the page still shows. While it loads: one loading line. The forecast never waits for it.
- Layout: a full-width row under the two lower columns above 1000 px, under a 1 px rule; one column below. The table uses the snow by model table's look, in both themes, with no colour of its own.

## Answers

The page expects this contract from the API. The API does not serve the route yet, so the section is switched off: the web server asks for the scores, and shows the section, only when `MEDI_ACCURACY_ENABLED` is `true`. It is unset everywhere today. The ticket that adds the route owns the contract: it confirms or changes it here and in the client together, then switches the setting on in the same change. With the setting on, a route that is missing (the router's own 404, no `code`) counts as a failed call and shows the didn't load sentence.

`GET /weather/accuracy?latitude=&longitude=`, signed in like every route.

| Case                           | Status | Body                          | Page                 |
| ------------------------------ | ------ | ----------------------------- | -------------------- |
| Scores for the nearest station | 200    | The fields below              | The table            |
| No station within 25 miles     | 404    | `{"code": "no_station"}`      | No station sentence  |
| Too few scored days            | 404    | `{"code": "not_enough_data"}` | Not enough data      |
| Anything else, or a timeout    | any    |                               | Didn't load sentence |
| Session refused                | 401    | `{"code": "unauthenticated"}` | Redirect to sign-in  |

The 200 body:

- `station`: `id`, `name`, `network` (`SNOTEL` or `BC snow station`; none means `SNOTEL`), `elevation` (feet), `distance` (miles from the point, at most 25: a farther station makes the answer unreadable, because the page says the station is within 25 miles), `url` (the station's https page: on `wcc.sc.egov.usda.gov` for SNOTEL, on `open.canada.ca` for British Columbia), as in `GET /snow/depth`. Other fields are ignored.
- `from`, `to`: the period's first and last day, `YYYY-MM-DD`, at most 61 days counting both ends.
- `models`: at most 20, each model once: `model` (the API's id, such as `NcepNbmConus`), `name` (`NBM`), `days` (whole days with both a forecast and a reading, no more than the period), `meanError` (mean of forecast minus measured water, inches a day; above 0 forecasts too much) and `meanAbsoluteError` (mean size of the gap, inches a day, 0 or more). Both are at most 100 in size.

One odd field makes the whole answer unreadable, so the page shows "didn't load" rather than a guessed score.

## Architecture

- `apps/web/app/forecast/forecast-accuracy.ts` (domain): the answer's types, the `ForecastAccuracySource` port, `asksAccuracy` (US only, the same rule as the measured depth), and the view: which models get a row, the order, and the words. Pure functions; unit tested in `forecast-accuracy.test.ts`.
- `apps/web/lib/medi-api-client.ts` (adapter): `getForecastAccuracy` calls `GET /weather/accuracy` with a 15-second timeout and maps the answers above. `toApiForecastAccuracy` checks the untrusted body. Tests: `apps/web/lib/forecast-accuracy-client.test.ts`.
- `apps/web/app/forecast/load.ts`: `loadAccuracy` runs the call with the session's token; it rejects only with the redirect to sign-in.
- `apps/web/app/forecast/accuracy-section.tsx`: the section, streamed in its own Suspense boundary, server-rendered.
- `apps/web/app/forecast/page.tsx` asks for it once the forecast is in; `forecast-screen.tsx` places it after the season snowpack.
- Page tests: `apps/web/app/forecast/accuracy-page.test.tsx`.

## Security

No new trust boundary: the Next.js server calls Medi's own API with the session's token, as for every other section, and the browser never calls the API. The answer is treated as untrusted: the only link it can put on the page must be https on the NRCS site, and text fields are length-capped and rendered as text.
