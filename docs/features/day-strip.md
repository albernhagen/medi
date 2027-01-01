# 14 days, day by day

The forecast page shows a strip of up to 14 day cards on Overview, after the danger and the next storm (MEDI-298). Andy asked to see up to 14 days, and to read them by day as well as by hour. The plan is `docs/product/redesign.md`, "Forecast page", item 5.

One in, one out: the strip replaces the "Snow by day" row that sat at the top of the snow field.

## Product

- Heading "14 days, day by day", then a closed "How to read this" (MEDI-707) with two sentences. Later days have fewer models, so their range narrows because models drop out, not because they agree. "The bar is that day’s snow: solid to the lowest model, lighter to the highest, and every day is on the same scale, 0 to 10″", where 10 is the scale's top. When the API sent today's sunrise and sunset, a quiet line, always in view, says "Today the sun rises at 7:02 AM and sets at 5:48 PM." It is at the far end of the heading's line above 1000 px, and under the heading on narrower screens.
- One card per day, up to the first 14 dates: 7 across above 1000 px, 5 from 701 to 1000 px. At 700 px and narrower, one row per day at least 48 px tall: weekday and date, the snow range over its bar, the sky word, then high and low (MEDI-707), with the light on a line under them. A row leaves out the snow type, gusts and model count.
- Each card shows:
  - weekday and date, "Fri Feb 20";
  - the snow from the lowest to the highest model, "5–9″", or "No snow" when the highest model has under 0.3″. Under 1″ an end has one decimal ("0.4–2″"); when both ends round alike it is one number ("6″");
  - a thin bar from zero, solid to the range's low end and lighter on to its high end, so days compare at a glance (MEDI-851). All the days share one scale: 0 to the largest high end among them, rounded up to a whole 5″ and at least 10″. No bar is cut off, and "No snow" is an empty track. Screen readers skip it, as the range text says the same;
  - one word for the kind of snow under the bar: Wet, Dense, Average, Light or Very light, or "Rain and snow" or "Rain" (MEDI-426). A day with under 0.5″ of average snow and no rain has none. Pressing, focusing or hovering it shows the water, the ratio and the snow in one line; the card itself shows no ratio or water. [Forecast water and the snow math](forecast-water-and-snow-math.md) has the limits;
  - a sky word from the point's hourly weather codes: Snow or Rain when that falls in at least 3 of the day's hours (Snow wins a tie), else the sky seen most between 6 AM and 6 PM (Sunny, Partly cloudy or Cloudy; a tie goes to the cloudier word);
  - under it, the light and the cloud percent, "Flat light, 80% cloud", with "models split" when the models' cloud is far apart (MEDI-661). [Light](light.md) has the rule. A day with no cloud data has no such line, and keeps its room;
  - the card's middle snow value, which the page keeps beside the range, is the average of those models, not their median;
  - high and low: the middle of the models' daily highs and lows, in °F;
  - peak gust: the middle of the models' highest gust that day, in mph;
  - "N of M models": how many models fully cover the day, of the models in consensus (every model but AIGFS).
- Days 8 to 14 look the same as days 1 to 7 (MEDI-619). See [days 8 to 14](long-range-chances.md).
- Which models count: a model whose day is partial (values for only some hours), or which has no snow total that day, is left out of that day's range, values and count. A day no model fully covers has no card. A value no model has shows a dash, never 0.
- A day is a link to Charts with the snow stake at 3 PM that day, or the day's nearest hour; its snow type word is a button of its own. The hourly charts show the reader's choice of 3, 7 or 14 days ([hourly charts](hourly-charts.md)); a day past the chosen range widens the charts to the smallest range that holds it (7 or 14 days) for this visit, without changing the saved choice. On a phone the charts scroll to the day instead ([the time axis](hourly-time-axis.md), MEDI-916). The stake's day has `aria-current="true"` and a 2 px border in the link colour (a ring on a phone's row); it is also the day the stake was left on in Charts.
- Light and dark come from the theme tokens: ink text, rule borders and a link-colour bar.

## Architecture

- `apps/web/app/forecast/day-strip.ts` (no React, no clock): `toDayCards` builds the cards from the API's per-model daily values (`partial`, `snowfall`, `high`, `low`, `maxWindGust`) and the point's hourly `conditions.weatherCode`; `daySky`, `snowRangeText`, `barTop`, `snowBar`, `barNote` and `sunTimes` hold the rules; the light comes from `light.ts`. Tested in `day-strip.test.ts`.
- `apps/web/app/forecast/stake.ts`: `stakeHourOn` picks the hour a chosen day puts the stake on, or null for a day past the charts.
- `apps/web/app/forecast/stake-link.tsx`: the snow field reports which date its stake is on, and the provider writes a changed day to the address with `history.replaceState`, 200 ms after it settles. The server passes the first date (the address's, else the stake's own) to the field and to the strip.
- `apps/web/app/forecast/day-strip-view.tsx`: draws the strip. A link can't hold a button, so the day's link holds the date and the snow and CSS stretches it over the card, with the word above it; the rest of the day (sky, light, temperatures, gusts, models) is that link's description for screen readers.
- `apps/web/lib/medi-api-client.ts` reads the new fields, all optional so an API from before MEDI-275 still reads: daily `high`, `low`, `maxWindGust`, `sunrise`, `sunset`, and `conditions.weatherCode`. A field that is there but the wrong type or length rejects the whole answer, as for every other series.
- `apps/web/app/forecast/sample.ts`: the test fixture computes the daily values from its hours and makes up weather codes, sunrise and sunset, since the sample has none.
- `apps/web/app/globals.css` and `forecast/overview.css` (the rows, and a card's spacing): `.day-strip`, `.day-cards` and `.day-card`.
- Tests: `day-strip.test.ts` (cards, partial days, uncovered days, 14 at most, words, bar and its scale, sky, sentence, the stake hour), `day-strip-page.test.tsx` (the page's strip, card contents, the marked card and its link, no "Snow by day" row, the layout rules) and `weather-forecast-client.test.ts` (the new fields).
- No API change: the Go API already sends these fields (MEDI-275).
- Claude's `get_forecast` gives the same numbers from a copy of these rules in Go, `apps/api/internal/weather/daily_consensus.go` ([Claude's weather tools](claude-weather-tools.md)). Change both together.
