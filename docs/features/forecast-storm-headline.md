# Storm headline

The forecast page's "Next storm" section describes the next storm as a whole: its total, when it starts and ends, its heaviest period, then the freezing level, wind and the cold after it (MEDI-297). Andy said the old headline "feels like it's missing some detail": it named only the snowiest single day in the next five, so a storm across Saturday and Sunday was cut in half.

## Product

- **A storm** is a run of hours in which more than half of the models that have a snowfall value for the hour show at least 0.05″. Dry gaps of up to 6 hours don't end it. A model whose run ends mid-storm stops counting from that hour; the others carry on. Only models in consensus count, so AIGFS never moves it.
- **The headline storm** is the first one in the next 14 days whose highest model total is 1″ or more. Smaller ones are only "snow".
- **Headline**, at the summary sentence size: the total as lowest to highest model, the start and end as a weekday and part of the day, and the heaviest 6 hours: "6–11″ from Friday evening to Sunday morning, heaviest Saturday afternoon." Morning is 5 to 11 AM, afternoon 12 to 4 PM, evening 5 to 9 PM, overnight 10 PM to 4 AM, named for the evening before. A day a week or more away adds its date: "Sunday morning (Jan 17)".
- A storm already falling in the current hour starts "Snowing now:" and counts only the hours still to come: "Snowing now: 6–11″ through Sunday morning, heaviest Saturday afternoon."
- A storm still snowing when the 14 days end is cut there, and the headline says so and gives no end: "About 5″ from Wednesday afternoon (Jan 20), still snowing when the 14 days end." Its total covers only the hours inside the 14 days. Snow within six hours past the limit counts as the same storm going on.
- The current hour counts whole, even late in it: the models give one value an hour, so "Snowing now" holds until the hour turns.
- A storm or snowfall with any hour past day 7 is always written low to high, never "about 5″" (MEDI-342): equal ends read "5.0–5.0″".
- The range uses only models with a value for every hour of the storm, since a model that stops mid-storm has a total that is too low.
- The storm's middle total is the average of those models' totals, and the heaviest 6 hours are picked by the models' average snowfall each hour, not their median.
- **Disagreement:** the headline adds "but the models disagree on how much" only when the models' water over the storm (rain included) differs by more than half of their average. Snow that differs only through the snow ratio is not disagreement.
- **Snow type**, 18 px, above the detail sentence: "Snow type: Dense", one word for the storm's snow. Pressing, focusing or hovering it shows the numbers: "0.8″ of water at about 14 to 1 makes 11″ of snow" ([how it is picked](forecast-water-and-snow-math.md), MEDI-426). It counts the models with every hour of the storm. A storm that runs past day 7 has no word, because it has no single total.
- **Detail sentence**, 18 px: the freezing level against the point's elevation when a model gives it ("freezing level stays below 8,000 ft", or "freezing level rises above this elevation on Saturday afternoon" from the first hour any model's freezing level is above the point). It is named as the freezing level, never as a snow level or as rain: snow often falls several hundred feet below it, and Medi does not work out a snow level, the highest middle gust and the way the wind blows from then, and the coldest middle temperature in the 24 hours after the storm.
- **Quiet line:** any smaller snowfall before the storm ("Before it: about 0.3″ Thursday overnight.") and the next storm after it, each with its range, and ", 2 of 5 models reach it" when fewer than all the models run that far.
- **No storm** of 1″ or more in 14 days: "No storm in the next 14 days." with "Next snow: ..." in the quiet line when there is a smaller snowfall.
- All times are the point's own: the API sends local times with their offset, and the words are read from them.

One in, one out: the storm headline replaces the old one-sentence summary of the snowiest day (`summarize` in `forecast.ts`, removed). It adds no screen, setting, store or endpoint.

## How it works

- `apps/web/app/forecast/storm.ts` (no React, no clock): `findStorms` finds the storms from the current hour to 14 days ahead; `stormHeadline` writes the three lines and passes on the snow type. Tested in `storm.test.ts` with fixed forecasts: one storm across two days, a storm under way, two storms, none, a model that ends mid-storm, disagreement, the freezing level, gaps and the parts of the day.
- `apps/web/app/forecast/view.ts`: `buildForecastView` passes every hour the API sent, the point's elevation and `now`.
- `apps/web/app/forecast/forecast-screen.tsx`: the headline (`summary`), the snow type (`storm-type`), the detail sentence (`storm-detail`) and the quiet line.
- `apps/web/app/forecast/forecast.ts` and `apps/web/lib/medi-api-client.ts`: each model's hourly `freezingLevel` in feet, which the API already sent. It is optional: a model without one, or an older API, still reads, but a value that is there must be one number or null per hour.
- The Areas page lead and the daily email may reuse `stormHeadline` later.
