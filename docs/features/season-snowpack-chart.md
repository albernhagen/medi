# Season snowpack chart on the forecast page

The forecast page says how this winter's snowpack compares with normal and draws the season's chart: the water in the snow climbing against the normal, over the range of past winters (MEDI-476). It works for US and Canadian points alike. The numbers come from `GET /snow/season` ([snowpack against normal](snowpack-normals.md)). They are snow water equivalent, the water held in the snow, never depth.

One in, one out: the section added one link to the row of jumps the page had then and replaced nothing; it is now in the [Snowpack view](area-views.md). The stations' 30-day depth charts stay, because depth has no published normal.

## Product

- **On Overview**, as its last line: "Snowpack is 124% of normal, 3 snow stations nearby". It links to the section, which names the station (MEDI-707). The count is there only when the page asked for the stations, which is for a US point. There is no line while it loads, when it is too early in the season to compare, when no station is in range, or when the call fails.
- **"Snowpack this season"**, after "Nearby stations and places", full width:
  - "124% of normal", or "Too early to compare" when the normal is under 1 inch. Then "11.8″ of water in the snow on Tue, Dec 29. Normal for the date is 9.5″." and "47% of the usual peak, 25.0″ around April 25.", left out when the station has no usual peak.
  - The station with its network, distance and elevation, a link to its page, what the normal is made from ("Normal is the 1991 to 2020 median." for SNOTEL, "Normal is the median of 32 years on record." for British Columbia and Alberta), and that the figures are water, not depth, with why water is the smaller number.
- **The chart** runs from October 1 to September 30, in inches of water from 0. A pale area covers the lowest to the highest past season and a stronger one the 10th to the 90th percentile. The normal is a dashed line. This season is the thickest line and ends in a dot at the latest reading. A day with no reading is a gap, never 0. A key names each mark in words. In Alberta the line starts at the first day Medi saved, because the province publishes only its last 5 days ([snowpack against normal](snowpack-normals.md)).
- **Compare a season**: a choice of the past seasons in the answer, with the highest and lowest peaks on record labelled. The chosen one is a further line in its own colour and dash, None at first. Every season is already on the page, so choosing one makes no request. Seasons line up by calendar date across leap years.
- **Reading a date**: hover, drag, tap, or use the slider under the chart, which takes the arrow keys. The reading gives the date, this season, normal, percent of normal and the compared season. The percent is hidden when the normal is under 1 inch. A date after the latest reading says "Not yet"; an earlier one with none says "No reading". The marker shows only while the reader is on a date (MEDI-819): a mouse over the chart, a finger's tap or drag until a tap outside the chart's block, or the keyboard's focus in that block. After that it fades out and the reading is the newest date's again. Comparing a season counts as in the block.
- **Screen readers** skip the drawing. The slider announces each date's reading with units in words, and a hidden table has one row per month, the 1st.
- **States**, one sentence each: loading; no station within 50 miles with a recent reading and a normal; too many requests; the call failed. The rest of the page shows in every case.
- **Sources** links the data's source and the station's page, with the statement the licence asks for. A British Columbia station credits the Province of British Columbia.
- A point outside the US and Canada, or with no known country, has no section and makes no call.
- Design rules: `design.md`, Snowpack this season.

## Architecture

- `apps/web/app/forecast/season-snowpack.ts` (domain): the answer's types, the `SnowSeasonSource` port, when to ask (`asksSnowSeason`), the words, the chart's paths and scale, a date's reading, and lining a past season up with this one. Pure functions; tested in `season-snowpack.test.ts`.
- The API keeps its summary for an hour and its history for six, so the summary can be a day ahead. The chart takes the summary's figures for its day, so the words and the chart agree.
- `apps/web/lib/medi-api-client.ts` (adapter): `getSnowSeason` calls `GET /snow/season` with a 20-second timeout. 404 `no_station` becomes "no station"; 429 the rate limit's sentence; anything else that fails is "unavailable". `toApiSnowSeason` checks the untrusted answer: links https and on the network's own site (`wcc.sc.egov.usda.gov` for SNOTEL; `open.canada.ca`, where the API's link to the province's dataset goes, or `gov.bc.ca` for British Columbia; `rivers.alberta.ca` for Alberta), a station within 50 miles, every day from October 1 to September 30 once, each value 0 to 500 inches or null, and at most 20 past seasons, each whole. One odd field makes the whole answer unreadable. Tests: `apps/web/lib/snow-season-client.test.ts`.
- `apps/web/app/forecast/season-snowpack-section.tsx`: the line and the section, each in its own Suspense boundary, from one shared answer.
- `apps/web/app/forecast/season-snowpack-chart.tsx`: the one browser component. The SVG stretches to its box with strokes that keep their width, and its text is HTML, so it never shrinks or scrolls sideways at 360 px.
- `apps/web/app/forecast/plot-pointer.ts`: the mouse and touch rules for moving a chart's marker, shared with the snow stake, as is the rule for when it is drawn (`nextDate` in `pinned-time.ts`, [pin a time](pin-chart-time.md)).
- `load.ts`, `page.tsx` and `forecast-screen.tsx` ask for it once the forecast is in and place it. It adds one API request to a forecast page ([rate limit](rate-limit.md)).
- Page tests: `season-snowpack-page.test.tsx`.

## Security

No new trust boundary: the Next.js server calls Medi's own API with the session's token, and the browser never calls it. Links are limited to the hosts above and text is rendered as text. See [forecast sources](../security/forecast-sources.md).
