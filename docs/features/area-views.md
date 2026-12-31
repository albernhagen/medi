# Area views

An area's page is five views under one sub nav: Overview, Weather, Avalanche, Snowpack and History (MEDI-706). Before, it was one page of 17.6 phone screens, and more sections were coming. Nothing was removed: every section moved to a view with its content and wording as they were. The decision is [ADR-0262](../architecture/adr/0262-area-page-as-five-views-of-one-address.md).

One in, one out: the sub nav replaces the "On this page" row of jumps (MEDI-431), and the Manage button replaces the header's row of buttons and its long address.

## Product

| View                 | Sections                                                                                                                                        |
| -------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------- |
| Overview (the first) | The "right now" line, the percent-of-normal line, weather warnings, "Avalanche danger", "Next storm" with the AI summary, "14 days, day by day" |
| Weather              | "What the weather office says" (or the town forecast), "What Chris Tomer says", "Hour by hour", "Snow by model"                                 |
| Avalanche            | "Avalanche danger", "What the avalanche center says" with the Regional Discussion and public reports                                            |
| Snowpack             | "Nearby stations and places", "Snowpack this season"                                                                                            |
| History              | "Forecast accuracy"                                                                                                                             |

- **Address:** `/forecast?latitude=…&longitude=…&view=weather`. No `view`, or one Medi doesn't know, opens Overview. Changing view keeps everything else in the address: the area, the elevation, the name and the chosen day.
- **Tabs:** a view with no section for this point has no tab, and its address opens Overview. History needs forecast accuracy to be switched on. When the weather forecast fails, Overview, Weather and Avalanche still show what they can.
- **Today's danger** sits beside "Avalanche": the highest number in its danger colour, then its word. Nothing shows without a current rating for today, such as for an expired forecast or one for tomorrow only.
- **Pinned:** the sub nav sticks to the top while a view scrolls, 48 px tall. Above 1000 px the area's name joins it there. When the hourly charts' stake row arrives, it pushes the sub nav out, so only one bar is ever pinned; the sub nav returns above and below the charts. A view chosen from the pinned bar opens at its top, still pinned.
- **Narrow screens:** one row that scrolls sideways inside itself, with a fade at a cut-off edge and the current link in view.
- **The chosen day:** a pressed day card on Overview, or the day the snow stake is left on in Weather, goes in the address as `day` and holds in the other views. A day the forecast no longer has is ignored.
- **Links between views:** the percent-of-normal line opens "Snowpack this season", and on Overview an avalanche forecast with no rating for today links to the center's text in the Avalanche view. Both keep the rest of the address, the chosen day too.
- **Old links:** an address that ends in a section and names no view opens the view that section lives in, scrolled to it: `#avalanche` opens Avalanche; `#discussion` and `#hourly` Weather; `#nearby`, `#nearby-map` and `#season-snowpack` Snowpack; `#forecast-accuracy` History; `#snow` stays on Overview. The daily email and the return after sign-in rely on this. It needs JavaScript; without it the address opens Overview.
- **Weather warnings:** each shows its title, and a press opens its text, so a long warning doesn't push today's danger off a phone's first screen.
- **Sources** are in the footer of every view, closed. `#sources` opens them. They list what the view shown used. The Open-Meteo credit always shows.
- **Without JavaScript** the sub nav's links work, and it is the charts' stake row that doesn't stick.

To check it: open an area at 390 px wide, press each view, and scroll. In Weather, scroll through the charts and watch the two bars change places. Then open `/forecast?latitude=39.1&longitude=-107.6#discussion`.

## Architecture

- `apps/web/app/forecast/page-sections.ts`: the views, and every section with its home. `view` is a required field of five values, so a section with none fails type checking. **A new section adds an entry here,** and `showsSection` decides where it renders. A test fails when a section's id is in the code and not in the list.
- `area-view.ts`: the rules, as plain functions: which view and day an address opens, the links between views, where an old link goes (`viewForSection`), when the bar is pinned (`placeBar`) and which edges fade. `area-tabs.ts`: which views a point has.
- `page.tsx` picks the view, then asks the API only for what that view shows. Every view asks for the saved areas and the forecast (the header) and the avalanche forecast (the danger in the sub nav). `areas/request-count.test.tsx` holds each view's list.
- `area-nav.tsx` (client): the bar. Its links are `next/link` without prefetch, so no view's data is asked for before a press.
- `stake-link.tsx` writes the chosen day with `history.replaceState`, which Next.js follows without a request.
- `view-link.tsx` (client): a link from one view to a section in another. It reads the browser's address, which has the chosen day.
- `area-nav.css`: the header, the bar and the views. `sources-disclosure.tsx`: the footer's disclosure. The header itself: [forecast heading](forecast-heading.md).
- Tests: `area-view.test.ts` (the rules), `area-nav.test.tsx` (old links, the pin and the day, on a stand-in for the browser), `area-views-page.test.tsx` (each view's sections, the tabs, the danger, the header, Sources, loading).
