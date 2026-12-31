# Area views

An area's page is five views under one sub nav: Overview, Weather, Avalanche, Snowpack and History (MEDI-706). Before, it was one page of 17.6 phone screens, and more sections were coming. Nothing was removed: every section moved to a view with its content and wording as they were. The decision is [ADR-0262](../architecture/adr/0262-area-page-as-five-views-of-one-address.md).

One in, one out: the sub nav replaces the "On this page" row of jumps (MEDI-431), and the Manage button replaces the header's row of buttons and its long address.

## Product

| View                 | Sections                                                                                                                                                                                                      |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Overview (the first) | Warning lines, four "right now" readings, the danger summary beside "Next storm", "14 days, day by day", the percent-of-normal line                                                                           |
| Weather              | "Hour by hour", "Snow by model", "What the weather office says" (or the town forecast), "What Chris Tomer says"                                                                                               |
| Avalanche            | Weather warnings in full, "Avalanche danger" with avalanche warnings first and the problems last, the AI summary's suggestions, "What the avalanche center says" with the Regional Discussion, public reports |
| Snowpack             | "Snowpack this season", then "Nearby stations and places": the stations, the map, the places                                                                                                                  |
| History              | "Forecast accuracy"                                                                                                                                                                                           |

The sections show in the order listed (MEDI-707).

- **Overview is short** (MEDI-707): the day's answer in about three phone screens. Each part ends in a link to the view with the detail. A part with no data is left out, with no dash and no empty heading.
  - **Height:** at most 1,600 px at 1280 px wide and 3,000 px at 390 px. A made-up Red Mountain Pass with an avalanche warning, 14 days, today's sun times and a three-sentence AI summary measured 1,563 px and 2,839 px. The light line on the day cards (MEDI-661) adds 33 px and 112 px to that, after the wide cards gave up some of their spacing: about 1,596 px and 2,951 px, so there is no room left at 1280 px. A part added here needs its height won back.
  - **Warnings:** a line each: the warning's name in bold, how long it runs, then "Read the warning", which opens its full text in the Avalanche view. The API sends no end time for an avalanche warning, so its line gives the forecast's.
  - **Danger:** one quiet line with the center, its zone, when the forecast expires and a link to the original. Then today and tomorrow side by side, each band a numbered chip in its danger colour, the word and the band. Then a line for each problem: name, likelihood, size and the slopes it is on, at any elevation. No drawings.
  - **Next storm:** the headline and detail, then a saved area's [AI summary](ai-summary.md) as one paragraph.
- **How to read this** (MEDI-707): the paragraphs that explain a section are in one closed disclosure at its top. What names a colour, a line or a number stays in view.
- **Address:** `/forecast?latitude=…&longitude=…&view=weather`. No `view`, or one Medi doesn't know, opens Overview. Changing view keeps everything else in the address: the area, the elevation, the name and the chosen day.
- **Tabs:** a view with no section for this point has no tab, and its address opens Overview. History needs forecast accuracy to be switched on. When the weather forecast fails, Overview, Weather and Avalanche still show what they can.
- **Today's danger** sits beside "Avalanche": the highest number in its danger colour, then its word. At 700 px and narrower the rating sits under "Avalanche", and the four names stay on one line (MEDI-741). Nothing shows without a current rating for today, such as for an expired forecast or one for tomorrow only.
- **Pinned:** the sub nav sticks to the top while a view scrolls, 48 px tall. Above 1000 px the area's name joins it there. When the hourly charts' stake row arrives, it pushes the sub nav out, so only one bar is ever pinned; the sub nav returns above and below the charts. A view chosen from the pinned bar opens at its top, still pinned.
- **Narrow screens:** one row that scrolls sideways inside itself when the links don't fit, with a fade at a cut-off edge and the current link in view. Overview, Weather, Avalanche and Snowpack fit at 360 px and wider.
- **The chosen day:** a day pressed on Overview opens Weather with the snow stake on it. That day, or the one the stake is left on, is in the address as `day` and holds in the other views. A day the forecast no longer has is ignored.
- **Links between views** keep the rest of the address, the chosen day too. On Overview an avalanche forecast with no rating for today links to the center's text.
- **Old links:** an address that ends in a section and names no view opens the view that section lives in, scrolled to it: `#avalanche` and `#alerts` open Avalanche; `#discussion` and `#hourly` Weather; `#nearby`, `#nearby-map` and `#season-snowpack` Snowpack; `#forecast-accuracy` History; `#snow` stays on Overview. The daily email and the return after sign-in rely on this. It needs JavaScript; without it the address opens Overview.
- **Weather warnings** in the Avalanche view: each shows its title, and a press opens its text.
- **Sources** are in the footer of every view, closed. `#sources` opens them. They list what the view shown used. The Open-Meteo credit always shows.
- **Without JavaScript** the sub nav's links work, and it is the charts' stake row that doesn't stick.

To check it: open an area at 390 px wide, press each view, and scroll. In Weather, scroll through the charts and watch the two bars change places. Then open `/forecast?latitude=39.1&longitude=-107.6#discussion`.

## Architecture

- `apps/web/app/forecast/page-sections.ts`: the views, and every section with its home. `view` is a required field of five values, so a section with none fails type checking. **A new section adds an entry here,** and `showsSection` decides where it renders. A test fails when a section's id is in the code and not in the list.
- `area-view.ts`: the rules, as plain functions: which view and day an address opens, the links between views, where an old link goes (`viewForSection`), when the bar is pinned (`placeBar`) and which edges fade. `area-tabs.ts`: which views a point has.
- `page.tsx` picks the view, then asks the API only for what that view shows. Every view asks for the saved areas and the forecast (the header) and the avalanche forecast (the danger in the sub nav). `areas/request-count.test.tsx` holds each view's list.
- `area-nav.tsx` (client): the bar. Its links are `next/link` without prefetch, so no view's data is asked for before a press.
- `overview.ts` (the words of the warning lines, danger and problems, tested in `overview.test.ts`), `overview-view.tsx` (what draws them) and `overview.css` are Overview's own. `how-to-read.tsx` is the disclosure.
- `stake-link.tsx` writes the chosen day with `history.replaceState`, which Next.js follows without a request.
- `view-link.tsx` (client): a link from one view to a section in another. It reads the browser's address, which has the chosen day.
- `area-nav.css`: the header, the bar and the views. `sources-disclosure.tsx`: the footer's disclosure. The header itself: [forecast heading](forecast-heading.md).
- Tests: `area-view.test.ts` (the rules), `area-nav.test.tsx` (old links, the pin and the day, on a stand-in for the browser), `overview-page.test.tsx` (Overview with and without data, its links, the order in each view), `area-views-page.test.tsx` (each view's sections, the tabs, the danger, the header, Sources, loading), `apps/web/e2e/area-nav.spec.ts` (in a browser, the four links fit a phone).
