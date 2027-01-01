# History section on the area page

The first section of an area's [History view](area-views.md) shows how avalanche danger and the listed problems changed over the last 7 days, 30 days or the season (MEDI-701, part of the area history epic MEDI-673).

One in, one out: adds a section and an address parameter. Nothing can go: no other screen shows a past day's danger. It needs no new tab, as it goes above "Forecast accuracy" in the History view.

## Product

- **Who has it:** every US and Canadian point with a weather forecast. Without one the section is gone, because the forecast gives the time zone that says which day is today. Only a saved area then keeps the History tab, for its [notes on the models](model-notes.md).
- **The heading** gives the area's name and own elevation. Switching the forecast to another elevation doesn't change it, because the history is the zone's.
- **The switch:** 7 days (opens first), 30 days, Season. Each range ends today, on the area's own calendar. The season starts on October 1 of the current winter. In summer it is the winter that ended, up to June 7, because the API gives at most 250 days.
- **The address keeps the range:** `history=30` or `history=season`; without it, 7 days. A link, a reload, another view and Back all keep it. A press changes the address without a new entry for Back.
- **Danger:** a row each for Alpine, Treeline and Below treeline, with a cell a day in its danger colour. The number shows where a cell is at least 26 px wide.
- **An outlined, empty cell** is a day with no saved forecast, or one whose forecast gave no rating, such as early season. It is never low danger. Today is one until the morning's run has saved its forecast.
- **Problems:** a row for each problem listed in the range, by the first day it was listed, with a bar on each such day. The bar is whiter the more likely the center said it was. Likelihoods given as a range use the higher end. A problem listed twice on a day has one bar, for the more likely one.
- **The legend** names the five levels, the outline and the likelihoods.
- **What is missing** is said in a sentence:
  - When the first days have no forecast, Season says "History starts on Wed, Dec 30." A shorter range says "The first forecast saved in these days is from Wed, Dec 30.", because it could start in a gap.
  - Days whose problems Medi didn't save are counted, so an empty row isn't read as no problem.
- **The source line** names and links the center, or each one when the range has more than one. It says that the forecast is for the whole zone and that one for several days shows on its first day only.
- **Loading, empty and error:** one plain sentence each, with the switch still there. Pressing a range that failed asks again. The rest of the page is not affected.
- **Screen readers:** each cell and bar has a name, such as "Mon, Dec 28, Alpine: 2 Moderate". A hidden table has a row for each day.
- **Phones:** row names go above each strip, and nothing scrolls sideways.
- **No connection:** a saved area's [kept copy](offline-pages.md) of the view has the strips as they were loaded, without the switch.

**Not here yet,** each with its own ticket: snow, temperature, wind and reported avalanches, a summary sentence, the season so far and a day's detail.

To check it: start the [made-up data](mock-season.md) stack, open Red Mountain Pass, press History and then each range. December 9 to 11 are High, and December 2 is an outline.

## Architecture

- `apps/web/app/forecast/history.ts` (domain): the days of each range, the `HistorySource` port, and everything the strips, the legend, the sentences and the table say. Pure functions.
- `apps/web/lib/medi-api-client.ts` (adapter): `getHistory` calls [`GET /history`](area-history.md) and waits up to 22 seconds, as the API takes up to 20. `toApiHistoryDays` checks the avalanche part of the untrusted answer. One odd day makes the whole answer unreadable.
- `history-section.tsx` (server): the heading, and the answer streamed in. `load.ts` has `loadHistory`, which makes the call with the session's token.
- `history-view.tsx` (client) and `history.css`: the switch and the strips. A press calls the server action `historyAction`, one request, and keeps the answer until the page's data is loaded again. The range is read from the address when the view is mounted, because Back can bring back a page from before a press.
- **The grid:** each strip is a `HistoryRow` with one CSS grid column a day, and the panel holds the number of days. A new strip is one more row in that panel. Whether the number fits is a container query, so it needs no script.
- Tests: `history.test.ts` (the rules, on the made-up season), `history-view.test.tsx` (presses), `history-page.test.tsx` (the page), `lib/history-client.test.ts` (the answer), and `e2e/history.spec.ts` in a real browser at 360 and 1280 px. `history-sample.ts` is the made-up season as the API answers it.

Security: [area history](../security/area-history.md). Requests: [rate limit](rate-limit.md).
