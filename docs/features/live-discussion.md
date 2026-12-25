# NWS discussion on the live forecast page

For a US point, `/forecast` shows the whole National Weather Service (NWS) Area Forecast Discussion for the point's region, the written reasoning NWS forecasters publish several times a day (MEDI-90). The Next.js server gets it from the API's [`GET /weather/discussion`](weather-discussion.md). It replaces the sample discussion the mock screen showed.

One in, one out: the section replaces the mock's sample discussion; no screen, setting or store is added.

## Product

- The section sits between the snow by model table and the footer (`design.md`, Order). It names the office, gives the issue time in the point's own time zone and links to the original on forecast.weather.gov.
- Every word NWS sent is shown, section by section, under its own heading with its period and issue time. Nothing is cut or summarised.
- Ordinary paragraphs, which NWS breaks at a fixed width, are joined back into paragraphs.
- A block whose rows line up in columns is a table. It keeps its line breaks and column spacing in its own box, which scrolls sideways when a row is wider than the screen, so the page itself never scrolls sideways at 360 px. The box takes keyboard focus (Tab) so it can be scrolled with the arrow keys. A block is a table when it has at least two rows, and every line but an optional title line on top is a row. A row has a bar between cells (`BOS: 65F (1889) | 49F (2015)`) or at least two gaps of two or more spaces (`PDT  47  32  50  35 /  10   0 100  20`). A gap right after a full stop, colon or comma doesn't count, since some offices put two spaces between sentences.
- In the watches and warnings section, a block that lists states (`WA...High Wind Watch ...`) keeps its line breaks and indents and still wraps. A warnings block written as ordinary paragraphs, with no state prefix, stays paragraphs.
- The table text is in the page's own font, Sofia Sans, with tabular figures (`design.md`, Type: one family), not a fixed-width font. Digits line up; letters and spaces are narrower or wider than a digit, so a column after a short or long value can sit a little off.
- The Discussion item in the navigation shows while the page has the section and opens it (`#discussion`). It needs JavaScript; without it the item is left out.

### When there is no discussion

| Case                                                | What the page shows                                                                                                                                                                         |
| --------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Forecast shown, NWS slow                            | The section's heading and "Loading the forecast discussion from the National Weather Service." until it comes, at most 15 seconds                                                           |
| Forecast shown, NWS failed, timed out or unreadable | "The NWS forecast discussion didn't load", in that section only, with a link to the point's NWS page                                                                                        |
| Point outside the US                                | No NWS section. A Canadian point shows Environment Canada's [town forecast](town-forecast-page.md) in its place, opened by the Discussion item; elsewhere no section and no Discussion item |
| Forecast failed, discussion came back               | The forecast's error, the form, then the discussion. With no forecast the point's zone is unknown, so the issue time is in UTC                                                              |
| Forecast failed, discussion failed too              | Only the forecast's error: the page can't tell a US point from another                                                                                                                      |

## Architecture

- `app/forecast/page.tsx` (entry point) awaits `loadForecast` (`load.ts`), then starts `loadDiscussion` without waiting for it, for every point but a Canadian one, which NWS doesn't cover. The section streams in through a React `Suspense` boundary (`DiscussionSlot` in `discussion.tsx`), so a slow or failed discussion never holds up or hides the forecast.
- `lib/medi-api-client.ts` (adapter) calls `GET /weather/discussion` with its own 15-second timeout. `toApiDiscussion` checks the answer: an office id of 3 or 4 capital letters, a valid issue time, text of at most 200,000 characters, and a link on `https://forecast.weather.gov`. Anything else is "unavailable". 404 `not_covered` is "not covered".
- `forecast.ts` (domain, no React): the port (`ForecastDiscussionSource`), `lookUpDiscussion` (no call when the point doesn't parse), `discussionShown` (text, failure or nothing, from the forecast's country and the discussion's answer), and `discussionSections`, which now returns blocks of three kinds: paragraph, lines and table.
- `view.ts` `buildDiscussionView` writes the issue time in the point's zone. `discussion.tsx` renders the section; `globals.css` styles `.discussion-table` and `.discussion-lines`.
- `app/shell/nav.tsx` shows the Discussion item while an element with id `discussion` is on the page, watching for it because the section streams in late.
- Tests: `forecast.test.ts` (the table and list rule on real samples from Pendleton, Great Falls and Boston, with a check that no word is lost; `discussionShown`), `page.test.tsx` (the page with the discussion, a failure, a timeout, a Canadian point, a failed forecast, a slow discussion, the CSS that keeps the page from scrolling sideways), `lib/weather-forecast-client.test.ts` (the adapter) and `app/shell/shell.test.tsx` (the navigation item).
- Security: [weather discussion](../security/weather-discussion.md).
