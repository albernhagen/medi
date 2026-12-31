# 14 days, day by day

The forecast page shows a strip of up to 14 day cards between the danger and next storm section and the forecasters' words (MEDI-298). Andy asked to see up to 14 days, and to read them by day as well as by hour. The plan is `docs/product/redesign.md`, "Forecast page", item 5.

One in, one out: the strip replaces the "Snow by day" row that sat at the top of the snow field.

## Product

- Heading "14 days, day by day". Under it one sentence: later days have fewer models, so their range narrows because models drop out, not because they agree. When the API sent today's sunrise and sunset, the same sentence ends with them: "today the sun rises at 7:02 AM and sets at 5:48 PM."
- One card per day, up to the first 14 dates. 7 across above 1000 px, 5 up to 1000 px, 3 up to 700 px and 2 at 480 px and narrower, so a 360 px phone shows 2 across with no sideways scroll.
- Each card shows:
  - weekday and date, "Fri Feb 20";
  - the snow from the lowest to the highest model, "5–9″", or "No snow" when the highest model has under 0.3″. Under 1″ an end has one decimal ("0.4–2″"); when both ends round alike it is one number ("6″");
  - a thin bar of that range on a fixed 0 to 10″ scale, so days compare at a glance. A range past 10″ stops at the end;
  - on days 1 to 7, one word for the kind of snow under the bar: Wet, Dense, Average, Light or Very light, or "Rain and snow" or "Rain" (MEDI-426). A day with under 0.5″ of average snow and no rain has none. Pressing, focusing or hovering it shows the water, the ratio and the snow in one line; the card itself shows no ratio or water. [Forecast water and the snow math](forecast-water-and-snow-math.md) has the limits;
  - a sky word from the point's hourly weather codes: Snow or Rain when that falls in at least 3 of the day's hours (Snow wins a tie), else the sky seen most between 6 AM and 6 PM (Sunny, Partly cloudy or Cloudy; a tie goes to the cloudier word);
  - the card's middle snow value, which the page keeps beside the range, is the average of those models, not their median;
  - high and low: the middle of the models' daily highs and lows, in °F;
  - peak gust: the middle of the models' highest gust that day, in mph;
  - "N of M models": how many models fully cover the day, of the models in consensus (every model but AIGFS). Past day 7 the snow comes from the ensembles, so the count reads "Sky, temps, gusts: N of M models", or "No model reaches this day" when none does.
- Days 8 to 14 (MEDI-342) show the ensembles' chance of 1″ or more and their 10th to 90th percentile range in place of the models' snow, with one line saying skill past a week is low. See [days 8 to 14](long-range-chances.md).
- Which models count: a model whose day is partial (values for only some hours), or which has no snow total that day, is left out of that day's range, values and count. A day no model fully covers has no card. A value no model has shows a dash, never 0.
- A card is a button, except for its snow type word, which is a second button. Pressing the card moves the snow stake to 3 PM that day (or the day's nearest hour) and scrolls the hourly charts into view. The hourly charts show the reader's choice of 3, 7 or 14 days ([hourly charts](hourly-charts.md)); a card past the chosen range widens the charts to the smallest range that holds its day (7 or 14 days) for this visit, without changing the saved choice. A card past the hours the page sent only scrolls. The card for the stake's day has `aria-pressed="true"` and a 2 px border in the link colour; it follows the stake as it moves.
- Light and dark come from the theme tokens: ink text, rule borders and a link-colour bar.

## Architecture

- `apps/web/app/forecast/day-strip.ts` (no React, no clock): `toDayCards` builds the cards from the API's per-model daily values (`partial`, `snowfall`, `high`, `low`, `maxWindGust`) and the point's hourly `conditions.weatherCode`; `daySky`, `snowRangeText`, `snowBar` and `stripNote` hold the rules. Tested in `day-strip.test.ts`.
- `apps/web/app/forecast/stake.ts`: `stakeHourOn` picks the hour a pressed card moves the stake to, or null for a day past the charts.
- `apps/web/app/forecast/stake-link.tsx`: a small store (`createStakeLinkStore`, tested without a browser in `stake-link.test.ts`) behind a React context. The snow field owns the stake's hour, tells the context which date it is on, and registers how to move it; a card asks the context to move. The server passes the stake's first date, so the first render already marks the right card.
- `apps/web/app/forecast/day-strip-view.tsx`: draws the strip. A button can't hold another, so the card's button holds the date and the snow and CSS stretches it over the card, with the word above it; the rest of the day (sky, temperatures, gusts, models) is that button's description for screen readers. `forecast-screen.tsx` places it and wraps it, the forecasters and the snow field in the context.
- `apps/web/lib/medi-api-client.ts` reads the new fields, all optional so an API from before MEDI-275 still reads: daily `high`, `low`, `maxWindGust`, `sunrise`, `sunset`, and `conditions.weatherCode`. A field that is there but the wrong type or length rejects the whole answer, as for every other series.
- `apps/web/app/forecast/sample.ts`: the test fixture computes the daily values from its hours and makes up weather codes, sunrise and sunset, since the sample has none.
- `apps/web/app/globals.css`: `.day-strip`, `.day-cards` and `.day-card`.
- Tests: `day-strip.test.ts` (cards, partial days, uncovered days, 14 at most, words, bar, sky, sentence, the stake hour), `day-strip-page.test.tsx` (the page's strip, card contents, the pressed card, no "Snow by day" row, the layout rules) and `weather-forecast-client.test.ts` (the new fields).
- No API change: the Go API already sends these fields (MEDI-275).
