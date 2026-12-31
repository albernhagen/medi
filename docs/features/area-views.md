# Area views

An area's page is seven views under one sub nav: Overview, Charts, Avalanche, Discussion, Tomer, Snowpack and History (MEDI-706, MEDI-757). Before, it was one page of 17.6 phone screens, and more sections were coming. Nothing was removed: every section moved to a view with its content and wording as they were. The decision is [ADR-0262](../architecture/adr/0262-area-page-as-five-views-of-one-address.md), changed by [ADR-0315](../architecture/adr/0315-forecasters-have-their-own-area-page-tabs.md).

One in, one out: the sub nav replaces the "On this page" row of jumps (MEDI-431), and the Manage button replaces the header's row of buttons and its long address. The Discussion and Tomer tabs (MEDI-757) take their sections out of the Weather view, now Charts.

## Product

| View                 | Sections                                                                                                                                                                                                      |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Overview (the first) | Warning lines, four "right now" readings, the danger summary beside "Next storm", "14 days, day by day", the percent-of-normal line                                                                           |
| Charts               | "By elevation" for an area with two or three ([forecast elevations](forecast-elevations.md)), "Hour by hour", "Snow by model"                                                                                 |
| Avalanche            | Weather warnings in full, "Avalanche danger" with avalanche warnings first and the problems last, the AI summary's suggestions, "What the avalanche center says" with the Regional Discussion, public reports |
| Discussion           | "What the weather office says", its full text open; for a Canadian point the town forecast                                                                                                                    |
| Tomer                | "What Chris Tomer says", for a saved area                                                                                                                                                                     |
| Snowpack             | "Snowpack this season", then "Nearby stations and places": the stations, the map, the places                                                                                                                  |
| History              | "Forecast accuracy"                                                                                                                                                                                           |

The sections show in the order listed (MEDI-707).

- **Overview is short** (MEDI-707): the day's answer in about three phone screens. Each part ends in a link to the view with the detail. A part with no data is left out, with no dash and no empty heading.
  - **Height:** at most 1,600 px at 1280 px wide and 3,000 px at 390 px. A made-up Red Mountain Pass with an avalanche warning, 14 days, today's sun times and a three-sentence AI summary measured 1,563 px and 2,839 px. The light line on the day cards (MEDI-661) adds 33 px and 112 px to that, after the wide cards gave up some of their spacing: about 1,596 px and 2,951 px, so there was no room left at 1280 px. The links to Discussion and Tomer (MEDI-757) add 44 px at 1280 px and 88 px at 390 px, and less space around Sources wins 52 px back. The browser tests' Red Mountain Pass, with no avalanche warning, now measures 1,589 px and 2,927 px. A part added here needs its height won back.
  - **Warnings:** a line each: the warning's name in bold, how long it runs, then "Read the warning", which opens its full text in the Avalanche view. The API sends no end time for an avalanche warning, so its line gives the forecast's.
  - **Danger:** one quiet line with the center, its zone, when the forecast was issued and expires, and a link to the original. Then today and tomorrow side by side, each band a numbered chip in its danger colour, the word and the band. Then a line for each problem: name, likelihood, size and the slopes it is on, at any elevation. No drawings.
  - **Next storm:** the headline and detail, then a saved area's [AI summary](ai-summary.md) as one paragraph, then links to Charts and, only when the point has those tabs, to Discussion and Tomer.
- **How to read this** (MEDI-707): the paragraphs that explain a section are in one closed disclosure at its top. What names a colour, a line or a number stays in view.
- **Address:** `/forecast?latitude=…&longitude=…&view=charts`. `view=weather`, the old name of Charts, still opens it; links Medi writes say `charts`. No `view`, or one Medi doesn't know, opens Overview. Changing view keeps everything else in the address: the area, the elevation, the name and the chosen day.
- **Tabs:** a view with no section for this point has no tab, and its address opens Overview. History needs forecast accuracy to be switched on. When the weather forecast fails, Overview and Avalanche still show what they can, and Discussion and Tomer when they have something.
  - **Discussion:** a US point with a forecast always has it; when the text didn't load, the view says so. A Canadian point has it unless Environment Canada answers that no town is near enough. Without a forecast it shows once a text comes back.
  - **Tomer:** only a saved area whose county has a summary of the newest video ([why there may be none](tomer-video-summary.md)).
  - **While the answer is on its way** the tab's place is held empty and the page doesn't wait. An address that names one of these views does wait, up to the 15 seconds the call may take.
- **Today's danger** sits beside "Avalanche": the highest number in its danger colour, then its word, on one line with the name. Its place is held from the first paint, as wide as the longest word, so no name moves when it arrives. Nothing shows without a current rating for today, such as for an expired forecast or one for tomorrow only.
- **Pinned:** the sub nav sticks to the top while a view scrolls, 48 px tall (taller with larger text). Above 1000 px the area's name joins it there. When the hourly charts' stake row arrives, it pushes the sub nav out, so only one bar is ever pinned; the sub nav returns above and below the charts. A view chosen from the pinned bar opens at its top, still pinned.
- **Narrow screens:** seven tabs are wider than a phone. They stay in one row that scrolls sideways inside itself, with a fade at a cut-off edge and the current link brought fully into view.
- **The chosen day:** a day pressed on Overview opens Charts with the snow stake on it. That day, or the one the stake is left on, is in the address as `day` and holds in the other views. A day the forecast no longer has is ignored.
- **Links between views** keep the rest of the address, the chosen day too. On Overview an avalanche forecast with no rating for today links to the center's text.
- **Old links:** an address that ends in a section and names no view opens the view that section lives in, scrolled to it: `#avalanche` and `#alerts` open Avalanche; `#hourly` opens Charts; `#discussion` Discussion; `#video-summary` Tomer; `#nearby`, `#nearby-map` and `#season-snowpack` Snowpack; `#forecast-accuracy` History; `#snow` stays on Overview. The daily email and the return after sign-in rely on this. It needs JavaScript; without it the address opens Overview. When the point turns out to lack the view, Overview shows.
- **Weather warnings** in the Avalanche view: each shows its title, and a press opens its text.
- **Sources** are in the footer of every view, closed. `#sources` opens them. They list what the view shown used. The Open-Meteo credit always shows.
- **Without JavaScript** the sub nav's links work, except a tab that waits for an answer, which doesn't show, and it is the charts' stake row that doesn't stick.

To check it: open an area at 390 px wide, press each view, and scroll. In Charts, scroll through the charts and watch the two bars change places. Then open `/forecast?latitude=39.1&longitude=-107.6#discussion`.

## Architecture

- `apps/web/app/forecast/page-sections.ts`: the views, and every section with its home. `view` is a required field of seven values, so a section with none fails type checking. **A new section adds an entry here,** and `showsSection` decides where it renders. A test fails when a section's id is in the code and not in the list.
- `area-view.ts`: the rules, as plain functions: which view and day an address opens, the links between views, where an old link goes (`viewForSection`), when the bar is pinned (`placeBar`) and which edges fade. `area-tabs.ts`: which views a point has. `areaTabs` gives each tab a yes or a promise, and `openView` picks the view, waiting only for the one the address names. `hasOfficeWords` in `town-forecast.ts` reads the answers for Discussion.
- `page.tsx` picks the view, then asks the API only for what that view shows. Every view asks for the saved areas and the forecast (the header) the avalanche forecast (the danger in the sub nav), a saved area's video summary and a Canadian point's town forecast (their tabs). `areas/request-count.test.tsx` holds each view's list.
- `area-nav.tsx` (client): the bar. Its links are `next/link` without prefetch, so no view's data is asked for before a press. A late tab is a `Suspense` boundary whose fallback holds its place.
- `overview.ts` (the words of the warning lines, danger and problems, tested in `overview.test.ts`), `overview-view.tsx` (what draws them) and `overview.css` are Overview's own. `how-to-read.tsx` is the disclosure.
- `stake-link.tsx` writes the chosen day with `history.replaceState`, which Next.js follows without a request.
- `view-link.tsx` (client): a link from one view to a section in another. It reads the browser's address, which has the chosen day.
- `area-nav.css`: the header, the bar and the views. `sources-disclosure.tsx`: the footer's disclosure. The header itself: [forecast heading](forecast-heading.md).
- Tests: `area-view.test.ts` (the rules), `area-nav.test.tsx` (old links, the pin and the day, on a stand-in for the browser), `overview-page.test.tsx` (Overview with and without data, its links, the order in each view), `area-views-page.test.tsx` (each view's sections, the tabs, the danger, the header, Sources, loading), `apps/web/e2e/area-nav.spec.ts` (the row in a real browser at 360 and 390 px, a late rating, 200% text, old links).
