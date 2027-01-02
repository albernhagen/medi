# Areas dashboard

`/areas` lists a signed-in user's saved areas (MEDI-97). It is the first page after sign-in. Areas are added from a forecast page's "Save this area" button or the map's Save (MEDI-323), which both open the [add-place sheet](add-a-place.md) (MEDI-349); the page has no coordinate form. It replaces the old empty state that said Medi couldn't save areas yet. The API it calls is in [saved-areas.md](saved-areas.md).

A new Areas feature gets its own `docs/features/<name>.md`, with its own Product and Architecture sections. Change this file only when something it describes changes.

## Product

- **The map** (MEDI-323, MEDI-322): beside the table above 1000 px, before it from 701 to 1000 px, and behind the Map button on a phone, the avalanche zones shaded by today's danger and each area's pin with its name and 7-day snow. Official places the user hasn't saved are small open dots (MEDI-847). Choosing a pin marks its row and scrolls to it; choosing a row, or its "Show on map" button from the keyboard, marks its pin and centres the map. A click on another place can save it as an area from this page. See [areas map](areas-map.md).
- **On a phone** (700 px and narrower, MEDI-649): a List and Map switch under the heading and its "Updated" line. One of the two shows at a time. The [install note](install-as-app.md), while it shows, is below the saved areas (MEDI-752).
  - **List**, the default: the lead sentence, the column buttons and the table. **Map**: the map, its instructions, credits and key.
  - The choice made with the switch is kept in the browser's localStorage (`medi.areasView`). Blocked storage or any other value there opens List, and the switch still works until the page is closed.
  - A list that didn't load (or was rate limited) and the sentence after a delete show in List even when Map was chosen. The kept choice doesn't change.
  - "Show on map" is on every row, at its top right. It shows the map with that area's pin marked, and is not kept as the choice.
  - A marked pin has a card under the map: the name, its 7-day snow, **Open forecast** and **Show in list**, which shows the table scrolled to that row.
  - With no saved areas, or without JavaScript, there is no switch. A first area saved from the map leaves the map on screen.
- **After sign-in** without a page to go back to, the browser opens `/areas`. A signed-in visit to `/` goes to `/areas` too (MEDI-311). With one, such as a forecast (MEDI-95), it goes back there as before. A signed-out visitor who opens `/areas` goes to sign in, then back to the dashboard.
- **The data's age** (MEDI-647): under the heading, when the page's data was loaded, the count and a Refresh button, "Updated 9:05 AM. 3 of 25 areas." See [refresh-page-data.md](refresh-page-data.md).
- **The lead** (MEDI-318): once every row has loaded, one sentence names the one or two areas with the highest average snow over 7 days, and any area under an avalanche warning: "Skyway (8″) and Mesa Lakes (4″) get the most snow over 7 days, and Red Mountain Pass is under an avalanche warning." With no snow in any area's week it says "No area has snow in the next 7 days". Until then a placeholder holds its space.
- **The comparison table** (MEDI-318, `docs/product/redesign.md`, "Areas page"): one row per area, with the columns Area; Danger today, tomorrow; Recent slides; Last 24 h; Snowpack; Next 24 h; 3 days; 7 days; 14 days; three days of weather with the freezing level; and three days of wind. The buttons above it choose which show ([area-glance.md](area-glance.md) has where each number comes from).
  - **Area:** the name, a link to `/forecast?latitude=…&longitude=…&area=<id>` (so the forecast page is headed with the area's name, [forecast heading](forecast-heading.md)), then in quiet text the area's default elevation (MEDI-652, [area elevations](area-elevations.md)) and avalanche center: "11,018 ft, CAIC", or "Pass, 11,018 ft, CAIC" when the user named the elevation. While the row loads or after it fails, the elevation is the one saved with the area; one that isn't known is left out. "Avalanche warning", "Avalanche watch" or "Special avalanche bulletin" follows in bold when one is in effect.
    - **Custom** (MEDI-847): a small outlined "Custom" tag after the name when the area is on a place of the user's own. Pointing at it says "Only you see this place". An area on an [official place](official-places.md) has no mark. Without JavaScript the tag shows too.
    - **Rain or thaw** (MEDI-637): "Rain possible Thu afternoon" when the freezing level goes above the area in the next 3 days; nothing otherwise.
    - **Good snow** (MEDI-637): a blue "Good snow" tag with its reason, "9″ of dry snow by Friday, light wind", when the next 3 days meet the API's rule ([area-glance.md](area-glance.md)). Never at High or Extreme danger or under an avalanche warning; the page checks this again.
    - **Other elevations** (MEDI-637): a "2 more elevations" button opens a row for each under the area's main row ([forecast-elevations.md](forecast-elevations.md)).
  - **Danger:** today and tomorrow on a line each: the day's highest level as a number on its danger colour, then its word ("Today 3 Considerable"), or "No rating". The forecast's problems follow in quiet text. A colour band down the row's leading edge has the higher of the two days, only when a day is rated. When the center publishes tomorrow's forecast in the afternoon, as Colorado does at 4:30 PM, today's danger stays until midnight in the area's time zone, with "From the forecast that ended at 4:30 PM" under it (MEDI-885, [area-glance.md](area-glance.md)). If Medi saved no forecast for today the line says "Today No saved rating", and the row sorts by tomorrow's. A forecast without band ratings shows the center's answer in words, with no colour.
  - **Recent slides** (MEDI-694): in the Safety group only, how many avalanches were reported within 31 miles in the last 7 days and the largest size, "6, up to 2.5", or "6" when no report has a size. A dash means none were reported, never that none happened. The heading's help text says both, and so does a quiet line under the table, for touch screens, which also credits and links the sources.
    - It counts only what every account may see, so never CAIC's records: a Colorado area normally has a dash, also for the people whose area page lists CAIC's avalanches.
    - It reads what Medi has stored and asks no source, so it can be up to 24 hours behind the [area page](avalanche-activity.md). When nothing was read from the sources in that time, or Medi otherwise can't say, the cell says "Didn't load".
  - **Last 24 h:** new snow at the nearest SNOTEL station, with its name; a dash when there is none.
  - **Snowpack** (MEDI-475): how the snowpack compares with normal, so a user can choose between areas by it. Three lines: "124% of normal", then the snow water ("11.8″ water"), then the station and its distance in quiet text ("Red Mountain Pass, 0.5 mi").
    - The station is the nearest SNOTEL, British Columbia or Alberta station within 50 miles with a normal ([snowpack against normal](snowpack-normals.md)).
    - When the normal is under 1 inch the first line is "Too early to compare" in quiet text, with the water. With no station in range it says "No station within 50 miles", and when the source failed or was slow with nothing recent saved, "Didn't load" (MEDI-816), both in quiet text.
    - No danger colour: those are for ratings only, and a low snowpack isn't one.
    - Under the table one quiet line credits each network the loaded rows use, with a link, and the Open Government Licence's statement for a British Columbia or Alberta station: "Snowpack from USDA NRCS SNOTEL and Province of British Columbia. Contains information licensed under…".
  - **Next 24 h, 3 days, 7 days** (MEDI-637): the models' average, "6″", over their likely range (25% to 75%) in quiet text, "likely 4–8″", and "Models split" when they are far apart. Whole inches from 1 inch up, one decimal below; a dash when no model covers the window. The numbers are for the area's default elevation. The 7-day cell has a bar of the likely range; every row's bar has the same scale, up to the most likely snow at any area's elevations.
  - **14 days** (MEDI-766): the same average and likely range, then how many models they rest on in quiet text, "3 models", because most models stop before day 14. Since it uses fewer models than 7 days, a row's 14-day number can be lower than its 7-day one. It runs to the end of the forecast's 14th day, today included. A dash when fewer than 2 models reach it, or when the API's answer for it is missing or malformed. It has no bar.
  - **Weather** (MEDI-641): Today, Tomorrow and the day after, headed by its weekday ("Sat"). Each has the sky word, the average high and low ("21° / 9°"), and the high's likely range in quiet text ("high likely 19–23°"), all at the area's default elevation.
    - The last column, Freezing level, is today's highest daytime level to the nearest 100 ft, with its likely range: "9,400 ft", "likely 9,000–9,800".
    - The third day's heading is "In 2 days" until a row loads, or while the areas' own dates differ (around midnight, across time zones).
    - A range that starts below zero says "to": "-5 to 3°".
  - **Wind** (MEDI-641): the same three days. Each has the average peak gust with where it comes from and its hour on the area's clock ("gusts 32 mph W, 2 PM"), its likely range ("likely 26–38"), and the average daytime wind ("wind 12 mph").
  - A missing weather or wind value is a dash, with words for screen readers saying what is missing; the rest of the cell and row still show. Neither group uses a danger colour.
  - On another elevation's row, wind and the freezing level say "same". Its weather is a dash: the API works out temperature and sky at the default elevation only.

### Inches or metric

The page is in the account's [units](unit-choice.md) (MEDI-899). The rest of this page gives the words in inches, which an account on inches sees unchanged. In metric:

| What                                   | Metric                                                                 |
| -------------------------------------- | ---------------------------------------------------------------------- |
| Snow: cells, lead, good snow, map pins | "15 cm", "likely 10–20 cm", "23 cm of dry snow by Friday, light wind"  |
| Snow water                             | Millimetres: "300 mm water"                                            |
| Temperature                            | °C: "-6° / -13°", "high likely -7 to -5°"                              |
| Wind                                   | "gusts 51 km/h NW, 2 PM", "likely 42–61", "wind 19 km/h"               |
| Elevations                             | "Pass, 3,358 m, CAIC"                                                  |
| Freezing level                         | To the nearest 50 m: "2,850 m", "likely 2,750–3,000"                   |
| Distances                              | "Red Mountain Pass, 0.8 km", "No station within 80 km", "within 50 km" |

- A screen reader hears the unit in words: "gusts 51 kilometres an hour from the northwest".
- When the units can't be read, the page is in inches.
- The sort uses the API's own numbers, so the order is the same in both.
- "likely 24–41 cm" is wider than "likely 10–16″": the range may go under "likely", and on a phone "cm" under its numbers. Two temperatures below zero may take two lines on a phone.
- A name the user gave an elevation stays as saved, also "1,500 ft above".

### Sorting, layout and states

- **Sorting:** every header is a button, and the sorted one carries `aria-sort` (`ascending` or `descending`). Pressing a new header sorts names A to Z and numbers most first (the forecast snow columns by the average, Snowpack by percent of normal, Recent slides by the count, a Weather day by its average high, a Wind day by its average peak gust, Freezing level by its average); pressing it again turns the order round.
  - Rows with no value in the column (loading, failed, no data, and for Snowpack any cell without a percent) go last either way; no recent slides counts as 0; ties keep the saved order.
  - With no choice saved the table is sorted by name, A to Z. A choice saved for a column the table no longer has is ignored; one saved before the Snowpack column still works.
  - An area moves together with its open elevation rows. In a narrow table, sort by danger from the Safety group.
  - The choice is kept in the browser's localStorage (`medi.areasSort`) and used the next time the page opens on that device. The page then opens on the column group that holds the sorted column, so a table sorted by peak gust opens on Wind.
- **Layout:** the table's columns follow the room the table has, not the screen's width (MEDI-322).
  - A table over 1040 px wide, which beside the map means a screen of about 1560 px or more, has room for more than one group: the Danger column stays beside every group, and Snow has Snowpack with it.
  - The Areas page is wider than a reading page: at most 76rem, and above 1000 px that plus the map's column; the lead sentence keeps a reading width.
  - Each day's danger is one line at every width: "Today" or "Tomorrow", then the number and word, with the day labels at one width so the ratings line up. The line never wraps (MEDI-614); the center's answer in words does.
  - In a table over 1040 px wide the cells' sides are 4 px instead of 8 so that line doesn't make the table scroll.
  - The snow columns' cells have 4 px sides at every width, so all five fit beside the map on a 1280 px screen (MEDI-766).
  - In a table of 728 px and narrower each row stacks (MEDI-637): the area across the row, then its numbers in columns every row and the headings share. A likely range never breaks in the middle; "likely" may sit on the line above it.
  - **The headings stay in view** in a stacked table, as on a phone (MEDI-990). While the list scrolls, the chosen group's column headings stay at the top of the screen, below the home-screen app's status bar, and still sort. The "Area" sort button above them scrolls away, and so do the column buttons; it shows again while it has keyboard focus. A link or button that gets keyboard focus scrolls clear of the headings. A wider table, and the page without JavaScript, scroll as before.
- **Column buttons** (MEDI-641): Snow (the five snow columns, shown first unless a saved sort is on another group's column), Safety, Weather, Wind and Snowpack, at every width (`aria-pressed`). One is chosen at a time; the Area column always stays.
  - In a table of 1040 px and narrower (phones, tablets, and beside the map on most laptops), both days' danger and the problems are under the area's name. With Safety chosen they are in the Danger column instead, where they can be sorted, with Recent slides beside it.
  - On a phone the five buttons share one line, at 14 px.
- **Loading:** each row streams in on its own. Until then it shows the area's name with its saved elevation, and a placeholder in each cell, three lines high like most loaded cells, so the table jumps little. The table re-sorts as rows arrive.
- **A row didn't load:** each of its cells says "Didn't load". One part failing (weather or avalanche) shows in its own cells only; see [area-glance.md](area-glance.md).
- **No areas, the first-area screen** (MEDI-666): when the list loaded and is empty, the page starts the user on their first area instead of showing a table.
  - It offers Medi's checked list of places: a filter, the list and a map of their pins ([pick a first area](official-places-picker.md), MEDI-845). That replaces the "Find a place" box, which now shows only in the two cases below.
  - **Any other place,** at `/areas?place=custom`, from the link "Somewhere else? Search the whole map or drop a pin". In order: "Where do you ride?", "Back to Medi's list of places", "Search for a pass, peak, ski area or town. Medi saves it and sends its forecast each morning.", a place search labelled "Find a place", "Or press any spot on the map below to save it.", then the map across the page's width. An address with a point, from "All seasons and filters" on an area's Maps tab, opens this too, with the map on the point.
  - **The list didn't load:** the same search and map, with one sentence in place of the link back: "Medi's list of places didn't load, so search for yours here or reload the page in a few minutes." Past the rate limit it says when to try again.
  - While it shows, the header has no search box, only the logo and Use my location, so there is one place to type (MEDI-723).
  - The search is the header's own box ([place search](place-search.md)): the same places, typing pause, keys and sentences, including the rate limit's. Its places list under it, and one opens its forecast, where Save this area is.
  - `/areas-table`, the page without JavaScript, always shows the search. It has no map, so it leaves out the line about pressing it; there the search opens the results page.
  - It never shows when the list didn't load or was rate limited.
- **The list didn't load** (API or database down): "Your areas didn't load", announced as an alert. The first-area screen never shows then.
- **Rename and Delete** are on each saved area's forecast page, not on the Areas page (MEDI-318, MEDI-317): open the area from the table. The Areas page keeps one status line, which announces a delete made on a forecast page, such as "Deleted Mesa Lakes.", also when the last area goes.
- **Rename and Delete on the forecast page (MEDI-317):** a saved area's forecast page shows Rename and Delete inside the Manage button beside its heading, for the area the heading names, with a name field (Save and Cancel; a refused name stays in the field with the reason), a confirm step ("Delete Mesa Lakes? This can't be undone."), Escape to cancel, and focus that returns to the button that opened it.
  - It doesn't use the browser's confirm window, and there is no undo.
  - Each button's name includes the area's, such as "Rename Mesa Lakes"; they are at least 44 px high and need JavaScript.
  - A point that isn't saved shows "Save this area" instead, and no Rename or Delete.
  - After a rename the page is read again, so the heading and title show the new name, and a status line says "Renamed Mesa Lakes to Skyway."
  - A refused name, or one with no clear answer, stays in the field with the reason.
  - After a delete the browser goes to the Areas page, whose status line says "Deleted Mesa Lakes."; an area that was already gone goes there too and says so.
  - With no clear answer to a delete the page stays, says Medi couldn't confirm it, and focus returns to Delete.
- **Navigation:** the Areas item opens `/areas` and is marked there. The owner also has an Admin item after it ([app-shell.md](app-shell.md)); the page itself has no Admin link (MEDI-639).
- **Save this area (MEDI-311):** a forecast page for a point that isn't saved shows a "Save this area" button beside its heading.
  - **On a phone** (700 px and narrower, MEDI-666) the button is in a bar fixed to the foot of the screen instead, full width, with "Adds it to Areas and the morning email." under it, so it stays in view on a long page. That line is short enough not to wrap, which keeps the bar within 72 px (MEDI-723). It sits just above the bottom navigation, does the same as the button, and goes once the area is saved. Without JavaScript, or in a browser too old to tell the page whether scripts run, the button stays under the heading and there is no bar.
  - It opens the [add-place sheet](add-a-place.md) (MEDI-349). The rest of this item is what it does without JavaScript, where the button posts a form ([ADR-0139](../architecture/adr/0139-save-an-area-in-one-step-with-no-coordinate-forms.md)).
  - One press saves the point through `POST /areas`, named after the place the heading shows (cut to 60 characters; a place with no usable name is named by its coordinates).
  - While it saves the button reads "Saving…" and can't be pressed again, so one press saves one area.
  - After a save the button goes and a line says "Saved as Grand Mesa. It is on your Areas page. Rename or delete it from its forecast."
  - When no clear answer comes back (a timeout or 5xx) the area may have been saved, so the button goes too: the line says Medi couldn't confirm the save and links to the Areas page, and a second press can't save the same point twice. Opening the forecast again shows the button if the area isn't there.
  - Any other failed save says why, announced as an alert, and keeps the button to try again:
    - a point outside the US and Canada (`not_covered`) or one the API can't read (`invalid_point`);
    - 25 areas already (`area_limit`): open one from the Areas page and delete it first.
  - After a save with no clear answer the Areas list is read again too.
  - When the saved areas can't be read, the forecast page shows as before, without the button.
- The page fits a 360 px screen with no sideways scrolling, also with a 60-character name: names, places, cells and the save messages wrap. If a column of a table that isn't stacked still can't fit, the table's own box scrolls sideways, never the page.
- **Without JavaScript** (MEDI-322): `/areas` sends the browser to `/areas-table`, the same page rendered whole on the server with every row's numbers, every column and every elevation's row, with no column buttons. Weather and wind headings then have their group's name, "Wind Today"; see [areas map](areas-map.md).

To check it: `docker compose up --build`, sign in at http://localhost:3000/sign-in (you land on `/areas`), pick Grand Mesa under "Where do you ride?" (it shows while you have no areas), or search for it in the header, open its forecast and press Save this area. Then press Save area and open Areas: the table shows it; sort by another column and reload to see the sort kept; open the area from the table and use Rename on its forecast page.

## Architecture

- **Domain** (`apps/web/app/areas/areas.ts`): the `ApiArea` shape, the `AreasSource` port (`listAreas`, `createArea`, `renameArea`, `deleteArea`), "Save this area" (`saveArea`, `placeAreaName`, `checkName`), the row actions (`renameSaved`, `deleteSaved`, which answer `done`, `gone`, `refused` or `unconfirmed`) and their sentences, the sentence for each refusal and the links. No Next.js or network code.
- **Adapter** (`apps/web/lib/medi-api-client.ts`): `listAreas` (GET `/areas`, 10-second timeout) and `createArea` (POST `/areas` as JSON, 20-second timeout), `renameArea` (PATCH `/areas/{id}`) and `deleteArea` (DELETE, 204 with no body), each with a 10-second timeout, on the same client as the forecast, with the session's token. The API's answer is untrusted: every field is checked, names and places are at most 200 characters, and a list of over 100 areas or with one odd area counts as not loaded.
- **Entry points:** `app/areas/page.tsx` renders the dashboard on the Next.js server; `app/areas/actions.ts` has the add-place sheet's actions, `saveAreaAction` for a save without JavaScript, and the forecast page controls' `renameAreaAction` and `deleteAreaAction`; each refreshes `/areas` after an answer, except a refused name or a refused save. The sheet's saves refresh nothing ([add a place](add-a-place.md)).
  - A save with a missing or refused session goes to sign-in and back to the same forecast.
  - An id that isn't letters, digits, `_` or `-` (1 to 100) never reaches a URL.
  - `app/areas/load.ts` reads the session cookie and turns a missing or refused session into a redirect to `/sign-in?next=/areas`. The browser never calls the API (ADR-0032).
- **Comparison table** (`app/areas/areas-table.tsx`, MEDI-318): a client component. `page.tsx` passes it each area's glance as a promise from the Next.js server; each row reads its own with React's `use` inside its own Suspense boundary, so it streams in alone, and the table notes each answer as it arrives (`app/areas/loaded-glances.ts`) to sort and to write the lead sentence.
  - A glance that is already an answer, as on `/areas-table`, is drawn straight into the page.
  - The saved sort is read after the first paint, so the server's markup and the browser's agree.
  - The columns, sort rules, saved sort, open areas, lead sentence, cell words and elevation rows are pure functions in `app/areas/compare.ts`.
- **First-area screen:** `page.tsx` asks for the official places only when the list of areas is empty and the address asks for no other place, and gives `AreasView` the [picker](official-places-picker.md). Without one, `FirstArea` in `app/areas/areas-view.tsx` shows: the header's `PlaceSearch` (`app/shell/place-search.tsx`) with its `label` set, which shows the label and names the second search on the page. The map keeps its place in the tree when the first area arrives, so a save sheet open on it stays open.
- **Status line** (`app/areas/area-rows.tsx`, `AreaNotice`): a client component that reads, once, the sentence a forecast page left for the Areas page and announces it.
- **Forecast page controls** (`app/areas/area-controls.tsx`, MEDI-317): a client component that holds the mode (view, edit, confirm), the focus moves and its status line, calling the server actions passed in from `app/areas/save-area.tsx`.
  - What it does with each answer (stay, keep the field, or go to the Areas page) is decided in the domain (`afterPageRename`, `afterPageDelete`). It reloads the page with the app router after a rename.
  - Before going to the Areas page it leaves the sentence in the tab's `sessionStorage`; the Areas page's status line reads it once and removes it. The sentence carries the time it was left and is dropped unsaid after 30 seconds, so an interrupted move (Back, or a redirect to sign-in) can't announce a delete much later. Without storage the list still shows what is saved.
  - `area-notice.test.ts` covers the hand-off with a stand-in for the tab's storage; the focus moves and the reload after a rename have no automated test (the [browser tests](browser-tests.md) open the Areas page but press nothing) and were checked by hand in a browser.
- **Save button** (`app/areas/save-area-form.tsx`): a client component whose press opens the add-place sheet. Without JavaScript it posts the place name and point as hidden fields; the server action checks them again, and so does the API. The phone's bar is a second submit button of the same form; `globals.css` shows one of the two, by width and `scripting`, and gives the page's foot room for the bar.
- **Forecast page:** `app/forecast/page.tsx` asks for the saved areas when it starts, and `app/areas/save-area.tsx` has the button, and what Manage holds for a saved area (picked as the heading picks it, with the link's area id). A point counts as saved when it is within 0.00001 degrees of an area.
- **Sign-in:** the return path may be `/areas` or `/areas?…` as well as `/forecast?…` (and `/notifications`, [notifications-page.md](notifications-page.md)), and a sign-in without one goes to `/areas` ([ADR-0070](../architecture/adr/0070-areas-dashboard-after-sign-in.md)).
- Tests: `app/areas/first-area.test.tsx` (the first-area screen, its search and the phone's Save bar), `app/areas/compare.test.ts` (sorting, the saved sort and open areas, the lead sentence, cell words, elevation rows), `app/areas/areas-table.test.tsx` (columns, `aria-sort`, placeholders, failed rows, elevation rows, the column buttons, no Rename or Delete on the page), `app/areas/areas.test.tsx` (rules, rows, states, the save button, the forecast page's Rename and Delete, 360 px rules), `app/areas/area-notice.test.ts` (the delete sentence handed to the Areas page), `app/areas/page.test.tsx` (page, actions, sign-in redirect, Save this area and Rename and Delete on the forecast page, against a fake API), `app/page.test.tsx` (the home page's redirect), `lib/areas-client.test.ts` (including PATCH and DELETE), and the sign-in and shell tests.
