# Avalanche forecast on a US point's page

For a US or Canadian point, `/forecast` shows the current avalanche forecast for the zone that covers it, from the API's [`GET /avalanche/forecast`](avalanche-forecast.md) (avalanche.org data, MEDI-102; Avalanche Canada for Canadian zones, [MEDI-76](avalanche-canada.md)). The Next.js server makes the call; the browser never does.

One in, one out: replaces the sample avalanche data, which stays only as a test fixture (`sampleAvalancheBody()` in `app/forecast/sample.ts`). No screen, setting, store or endpoint is added. The navigation's Avalanche item, which MEDI-88 removed until this section existed, comes back.

## Product

- **Danger block** (design.md, Components) sits beside the summary, headed with the center's name ("Colorado Avalanche Information Center"), since a CAIC zone's name is only "CAIC zone". Other zone names show under the heading. Under them: the issue and expiry times in the point's time zone and a link to the original forecast, then "Danger on the forecast day", the mountain with three bands and, beside it, each band's level number and word ("4 High") over its name ("Above treeline"). A line under it gives the next day in words ("Next day: 3 Considerable above, near and below treeline."). "Today" belongs to the forecast, not the clock: Colorado issues at 4:30 PM for the next day, so the times sit beside the danger.
- **The center's words** sit in the column beside the snow by model table: "Word for word from" the center, the author when there is one, the issue time and the original's link. Then the bottom line as a quote, each problem with its aspect and elevation rose, likelihood, size ("Size 1 to 1.5") and its own notes, and the whole discussion. An empty part is left out. With no discussion (Colorado) it says "{center}'s full discussion is on its site. Read it there."
- **Field reports**: under the forecast, a link to CAIC's field reports (https://avalanche.state.co.us/observations/view-field-reports), or to the center's own site for other centers. Medi doesn't list US reports: avalanche.org's observations API needs an approved origin and CAIC has no public feed (checked 2026-12-25).
- Ratings and words are shown as the center gave them. A band's level must match its word in the answer, or the page counts the answer as failed rather than guess.
- The center's text keeps its paragraphs, lists, tables and links. A wide table scrolls in its own box; long words and links wrap, so a 360 px screen never scrolls sideways. Problems go to one column on phones.
- The navigation's Avalanche item opens the section (`#avalanche`) whenever the page has it.

### Other answers

None of these shows a danger colour, and none can read as low danger.

| Case                                    | What the page shows                                                                                                                                                                    |
| --------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Expired, or no expiry time              | "This avalanche forecast expired {time}, so Medi shows no danger rating." and a link to the center. None of the old text or problems                                                   |
| `linkOnly` (all of Utah)                | "The zone's single rating" with the overall rating, "One rating for the whole zone, from avalanche.org's map." and that the center publishes the full forecast on its own site, linked |
| `kind` summary (Mount Washington early) | "{center} published a summary and gave no danger ratings." and its full text                                                                                                           |
| Every band of a day unrated             | "No rating" in quiet text and "The center gave no danger rating for this day."                                                                                                         |
| No zone (404 `no_zone`)                 | "No US avalanche center forecasts for this point." with a link to avalanche.org                                                                                                        |
| Off-season (404 `off_season`)           | "The avalanche center for this point is off-season and has no current forecast."                                                                                                       |
| No forecast now (404 `no_forecast`)     | "The avalanche center for this point has no forecast for its zone right now."                                                                                                          |
| Failed, timed out or unreadable         | "The avalanche forecast didn't load", with a link to avalanche.org. The weather still shows                                                                                            |
| Slow                                    | "Loading the avalanche forecast from avalanche.org." in the danger block's place, at most 15 seconds                                                                                   |
| The weather forecast failed             | The avalanche forecast still shows beside the error, with times in UTC                                                                                                                 |
| A Canadian point                        | No call and no section                                                                                                                                                                 |

## Architecture

- `app/forecast/page.tsx` (entry point) awaits the weather forecast, then starts `loadAvalanche` (`load.ts`) without waiting for it, unless the point is outside the US and Canada. A failed weather forecast still asks. Two React `Suspense` boundaries wait on that one call: `AvalancheSlot` (the danger block, in the top row) and `AvalancheDetailsSlot` (the center's words, left of the table). Both are in `avalanche.tsx`. `forecast-screen.tsx` takes them as `avalanche` and `avalancheText`.
- `lib/medi-api-client.ts` (adapter) `getAvalancheForecast` calls the route with its own 15-second timeout. `toApiAvalancheForecast` reads the answer: every band a level of 1 to 5 with its own word, or no rating; at most 3 days and 10 problems; texts at most 200,000 characters; the original's link http or https. One odd part makes the whole answer unreadable. Go's zero time for a missing expiry is read as none, and such a forecast counts as expired. 404 `no_zone`, `off_season` and `no_forecast` keep their names; anything else is "unavailable".
- `app/forecast/avalanche-forecast.ts` (domain, no React): the port (`AvalancheForecastSource`), `asksAvalanche`, `lookUpAvalanche`, `avalancheShown` (which case the page shows), danger rows and words, problems and the field reports link.
- `app/forecast/center-html.ts` (domain) parses the center's HTML into a tree of the API's own short list of tags (headings become `h4`), with only an http(s) link's address kept. Scripts, styles and similar tags go with their content; other tags go and their words stay. It closes tags as a browser would, so the page matches. `CenterText` in `avalanche.tsx` builds React elements from the tree, so nothing is ever set as HTML.
- `globals.css` adds `.center-text`, `.center-table`, `.danger-single`, the quote marks and the phone rule for `.problem-list`. An empty `.forecast-left` hides, so the table takes its place.
- Tests: `avalanche-forecast.test.ts` (domain), `center-html.test.ts` (the parser, with a script tag and event handlers), `lib/avalanche-client.test.ts` (adapter), `avalanche-page.test.tsx` (the page for each case above, the Canadian point, navigation and the CSS for 360 px).
- Security: [avalanche forecast on the page](../security/avalanche-forecast-page.md).
