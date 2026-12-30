# Measured snow depth on the forecast page

A US point's forecast page shows how deep the snow has actually been: the last 30 days measured at the nearest SNOTEL station (the USDA's automatic mountain snow stations), in a "Measured snow depth" section under the snow field, beside the snow by model table above 1000 px (MEDI-192; moved by MEDI-290). The forecast itself is every model's estimate. Nothing is replaced. The season's water in the snow is a section of its own below it ([season snowpack chart](season-snowpack-chart.md)).

## Product

- Shown only for a point the forecast places in the US. A Canadian point, or one whose country the forecast doesn't know, has no section and makes no call.
- The section leads with the newest reading and its date, "44″ on Sat, Dec 26", then the change over 7 days, "Up 3″ in 7 days". The change is left out when the newest reading or the day 7 days before it has no reading.
- One line names the station, its distance and elevation, and how far above or below the point it sits: "Red Mountain Pass SNOTEL, 0.5 miles away at 11,060 ft, 62 ft below this point." It says depth at the point can differ with elevation, wind and aspect, and links to the station's page on the NRCS site.
- A 30-day chart on the snow field colour: solid white from 0 up to each day's depth. A day with no reading is a gap, never 0. The scale starts at 0 and reaches at least 10″. Four date labels, a week apart, end on the newest day.
- Screen readers skip the drawing and read a table of every day's depth, or "No reading".
- No station within 25 miles: one sentence, no chart. The call failed or timed out (15 seconds): one sentence saying the depth didn't load. While it loads: one loading line. The forecast never waits for it.
- Design rules: `design.md`, Measured snow depth.

## Architecture

- `apps/web/app/forecast/measured-depth.ts` (domain): the answer's types, the `SnowDepthSource` port, `asksSnowDepth` (US only), and the view: the words, the 7-day change and the chart's geometry, using `chart-geometry.ts` for the scale. Pure functions; unit tested in `measured-depth.test.ts`.
- `apps/web/lib/medi-api-client.ts` (adapter): `getSnowDepth` calls the API's `GET /snow/depth` ([snow depth](snow-depth.md)) with a 15-second timeout. 404 `no_station` becomes "no station"; anything else that fails is "unavailable". `toApiSnowDepth` checks the untrusted answer: the station link must be https on `wcc.sc.egov.usda.gov`, every day a date exactly one calendar day after the one before (the chart and the 7-day change count entries as days), with a depth from 0 to 1,000″ or null, at most 60 days. One odd field makes the whole answer unreadable. The API's `latest` is not kept; the page finds the newest reading in the days it draws. Tests: `apps/web/lib/snow-depth-client.test.ts`.
- `apps/web/app/forecast/load.ts`: `loadSnowDepth` runs the call with the session's token; it rejects only with the redirect to sign-in.
- `apps/web/app/forecast/measured-depth-section.tsx`: the section, streamed in its own Suspense boundary. Server-rendered: the SVG stretches sideways to the column (`preserveAspectRatio="none"`, strokes that don't scale), and its labels are HTML, so text never shrinks and the page never scrolls sideways at 360 px.
- `apps/web/app/forecast/page.tsx` asks for it once the forecast is in; `forecast-screen.tsx` places it between the snow field and the avalanche text.
- Page tests: `apps/web/app/forecast/measured-depth-page.test.tsx`.
