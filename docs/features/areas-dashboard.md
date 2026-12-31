# Areas dashboard

`/areas` lists a signed-in user's saved areas (MEDI-97). It is the first page after sign-in. Areas are added from a forecast page's "Save this area" button or the map's Save (MEDI-323), which both open the [add-place sheet](add-a-place.md) (MEDI-349); the page has no coordinate form. It replaces the old empty state that said Medi couldn't save areas yet. The API it calls is in [saved-areas.md](saved-areas.md).

A new Areas feature gets its own `docs/features/<name>.md`, with its own Product and Architecture sections. Change this file only when something it describes changes.

## Product

- **The map** (MEDI-323, MEDI-322): beside the table above 1000 px and before it on narrower screens, the avalanche zones shaded by today's danger and each area's pin with its name and 7-day snow range. Choosing a pin marks its row and scrolls to it; choosing a row, or its "Show on map" button from the keyboard, marks its pin and centres the map. A click on another place can save it as an area from this page. See [areas map](areas-map.md).
- **After sign-in** without a page to go back to, the browser opens `/areas`. A signed-in visit to `/` goes to `/areas` too (MEDI-311). With one, such as a forecast (MEDI-95), it goes back there as before. A signed-out visitor who opens `/areas` goes to sign in, then back to the dashboard.
- **The data's age** (MEDI-647): under the heading, when the page's data was loaded, the count and a Refresh button, "Updated 9:05 AM. 3 of 25 areas." See [refresh-page-data.md](refresh-page-data.md).
- **The lead** (MEDI-318): once every row has loaded, one sentence names the snowiest one or two areas over 7 days with their ranges, and any area under an avalanche warning: "Skyway (4.0–12.0″) and Mesa Lakes (2.0–6.0″) get the most snow over 7 days, and Red Mountain Pass is under an avalanche warning." With no snow in any area's week it says "No area has snow in the next 7 days". Until then a placeholder holds its space.
- **The comparison table** (MEDI-318, `docs/product/redesign.md`, "Areas page"): one row per area, with the columns Area; Danger today, tomorrow; Last 24 h; Snowpack; Next 24 h; 3 days; 7 days; Freezing level ([area-glance.md](area-glance.md) has where each number comes from).
  - **Area:** the name, a link to `/forecast?latitude=…&longitude=…&area=<id>` (so the forecast page is headed with the area's name, [forecast heading](forecast-heading.md)), then the elevation and avalanche center, and "Avalanche warning", "Avalanche watch" or "Special avalanche bulletin" in bold when one is in effect.
  - **Danger:** today and tomorrow, each a small three-band mark in the danger colours beside the level and word ("Today 3 Considerable"), then today's problems in quiet text. A forecast without band ratings shows the center's answer in words, with no colour.
  - **Last 24 h:** new snow at the nearest SNOTEL station, with its name; a dash when there is none.
  - **Snowpack** (MEDI-475): how the snowpack compares with normal, so a user can choose between areas by it. Three lines: "124% of normal", then the snow water ("11.8″ water"), then the station and its distance in quiet text ("Red Mountain Pass, 0.5 mi").
    - The station is the nearest SNOTEL, British Columbia or Alberta station within 50 miles with a normal ([snowpack against normal](snowpack-normals.md)).
    - When the normal is under 1 inch the first line is "Too early to compare" in quiet text, with the water. With no station, a failed source, or an API without the field, a dash.
    - No danger colour: those are for ratings only, and a low snowpack isn't one.
    - Under the table one quiet line credits each network the loaded rows use, with a link, and the Open Government Licence's statement for a British Columbia or Alberta station: "Snowpack from USDA NRCS SNOTEL and Province of British Columbia. Contains information licensed under…".
  - **Next 24 h, 3 days, 7 days:** the lowest to highest model, "2.0–6.0″", one number when they agree, a dash when no model covers the window. The 7-day cell has a bar of the range against the snowiest area.
  - **Freezing level:** today and tomorrow, each the day's lowest to highest level to the nearest 100 ft ("Today 8,200–10,400 ft"), one number when they round the same, a dash when no model has the day. A quiet line under them says where today's level sits against the area's own elevation: "Above this area all day", "Below this area all day" or "Crosses this area today". Wind, temperature and weather are on each area's forecast page, not here: a single highest gust with no time beside it said little (Andy, 2026-12-30).
- **Sorting:** every header is a button, and the sorted one carries `aria-sort` (`ascending` or `descending`). Pressing a new header sorts names A to Z and numbers most first (Snowpack by percent of normal, highest first); pressing it again turns the order round.
  - Rows with no value in the column (loading, failed, no data, and for Snowpack "Too early to compare" or a dash) go last either way; ties keep the saved order.
  - With no choice saved the table is sorted by name, A to Z. Freezing level sorts by today's highest. A choice saved for a column the table no longer has is ignored; one saved before the Snowpack column still works.
  - The choice is kept in the browser's localStorage (`medi.areasSort`) and used the next time the page opens on that device.
- **Layout:** the table's columns follow the room the table has, not the screen's width (MEDI-322).
  - All eight show in a table over 1040 px wide, which beside the map means a screen of about 1560 px or more; in a narrower one the column buttons below choose them.
  - The Areas page is wider than a reading page: at most 76rem, and above 1000 px that plus the map's column; the lead sentence keeps a reading width.
  - In the danger cell each day is one line at every width: "Today" or "Tomorrow", the three-band mark, then the number and word, with the day labels at one width so the ratings line up. The column is never narrower than its longest day and rating, such as "Tomorrow 3 Considerable" (MEDI-614); the center's answer in words still wraps.
  - When all eight columns show, the cells' sides are 4 px instead of 8 so that line doesn't make the table scroll.
  - A column's heading and a snow range never break in a table over 728 px, and a freezing level range never breaks; in a table of 1168 px and wider each freezing level sits beside its day, and narrower it goes under its day, which keeps the eight columns narrower; a station's name under a number may wrap.
  - (The table's danger line has its own class, `danger-line`: it once shared `danger-day` with the forecast page's danger block, whose grid stacked every part on its own line.)
- **Column buttons:** in a table of 1040 px and narrower (phones, tablets, and beside the map on most laptops), the Area column stays and Snow, Safety, Freezing level and Snowpack buttons (`aria-pressed`) choose the other columns: Snow (the four snow columns, the first shown), Safety (danger), Freezing level, Snowpack (its own button, so the Snow group doesn't get a fifth column). The four buttons fit a 360 px screen side by side.
- **Loading:** each row streams in on its own. Until then it shows the area's name and a placeholder in each cell, three lines high like a loaded cell, so the table doesn't jump. The table re-sorts as rows arrive.
- **A row didn't load:** each of its cells says "Didn't load". One part failing (weather or avalanche) shows in its own cells only; see [area-glance.md](area-glance.md).
- **No areas:** "No areas yet", with a sentence that says to search for a place at the top of the page, then press Save this area on its forecast.
- **The list didn't load** (API or database down): "Your areas didn't load", announced as an alert. The empty state never shows then.
- **Rename and Delete** are on each saved area's forecast page, not on the Areas page (MEDI-318, MEDI-317): open the area from the table. The Areas page keeps one status line, which announces a delete made on a forecast page, such as "Deleted Mesa Lakes.", also when the last area goes.
- **Rename and Delete on the forecast page (MEDI-317):** a saved area's forecast page shows Rename and Delete under its heading, for the area the heading names, with a name field (Save and Cancel; a refused name stays in the field with the reason), a confirm step ("Delete Mesa Lakes? This can't be undone."), Escape to cancel, and focus that returns to the button that opened it.
  - It doesn't use the browser's confirm window, and there is no undo.
  - Each button's name includes the area's, such as "Rename Mesa Lakes"; they are at least 44 px high and need JavaScript.
  - A point that isn't saved shows "Save this area" instead, and no Rename or Delete.
  - After a rename the page is read again, so the heading and title show the new name, and a status line says "Renamed Mesa Lakes to Skyway."
  - A refused name, or one with no clear answer, stays in the field with the reason.
  - After a delete the browser goes to the Areas page, whose status line says "Deleted Mesa Lakes."; an area that was already gone goes there too and says so.
  - With no clear answer to a delete the page stays, says Medi couldn't confirm it, and focus returns to Delete.
- **Admin:** a link under the table, for the owner only. It opens `/admin`, where Invites is ([invites.md](invites.md)).
- **Navigation:** the Areas item opens `/areas` and is marked there.
- **Save this area (MEDI-311):** a forecast page for a point that isn't saved shows a "Save this area" button under its heading.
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
- The page fits a 360 px screen with no sideways scrolling, also with a 60-character name: names, places, cells and the save messages wrap. If a column still can't fit, the table's own box scrolls sideways, never the page.
- **Without JavaScript** (MEDI-322): `/areas` sends the browser to `/areas-table`, the same page rendered whole on the server with every row's numbers and every column; see [areas map](areas-map.md).

To check it: `docker compose up --build`, sign in at http://localhost:3000/sign-in (you land on `/areas`), search for Grand Mesa in the header, open its forecast, press Save this area, go through the sheet and press Save, then open Areas: the table shows it; sort by another column and reload to see the sort kept; open the area from the table and use Rename on its forecast page.

## Architecture

- **Domain** (`apps/web/app/areas/areas.ts`): the `ApiArea` shape, the `AreasSource` port (`listAreas`, `createArea`, `renameArea`, `deleteArea`), "Save this area" (`saveArea`, `placeAreaName`, `checkName`), the row actions (`renameSaved`, `deleteSaved`, which answer `done`, `gone`, `refused` or `unconfirmed`) and their sentences, the sentence for each refusal and the links. No Next.js or network code.
- **Adapter** (`apps/web/lib/medi-api-client.ts`): `listAreas` (GET `/areas`, 10-second timeout) and `createArea` (POST `/areas` as JSON, 20-second timeout), `renameArea` (PATCH `/areas/{id}`) and `deleteArea` (DELETE, 204 with no body), each with a 10-second timeout, on the same client as the forecast, with the session's token. The API's answer is untrusted: every field is checked, names and places are at most 200 characters, and a list of over 100 areas or with one odd area counts as not loaded.
- **Entry points:** `app/areas/page.tsx` renders the dashboard on the Next.js server; `app/areas/actions.ts` has the add-place sheet's actions, `saveAreaAction` for a save without JavaScript, and the forecast page controls' `renameAreaAction` and `deleteAreaAction`; each refreshes `/areas` after an answer, except a refused name or a refused save.
  - A save with a missing or refused session goes to sign-in and back to the same forecast.
  - An id that isn't letters, digits, `_` or `-` (1 to 100) never reaches a URL.
  - `app/areas/load.ts` reads the session cookie and turns a missing or refused session into a redirect to `/sign-in?next=/areas`. The browser never calls the API (ADR-0032).
- **Comparison table** (`app/areas/areas-table.tsx`, MEDI-318): a client component. `page.tsx` passes it each area's glance as a promise from the Next.js server; each row reads its own with React's `use` inside its own Suspense boundary, so it streams in alone, and the table notes each answer as it arrives (`app/areas/loaded-glances.ts`) to sort and to write the lead sentence.
  - A glance that is already an answer, as on `/areas-table`, is drawn straight into the page.
  - The saved sort is read after the first paint, so the server's markup and the browser's agree.
  - The columns, sort rules, saved sort, lead sentence and cell words are pure functions in `app/areas/compare.ts`.
- **Status line** (`app/areas/area-rows.tsx`, `AreaNotice`): a client component that reads, once, the sentence a forecast page left for the Areas page and announces it.
- **Forecast page controls** (`app/areas/area-controls.tsx`, MEDI-317): a client component that holds the mode (view, edit, confirm), the focus moves and its status line, calling the server actions passed in from `app/areas/save-area.tsx`.
  - What it does with each answer (stay, keep the field, or go to the Areas page) is decided in the domain (`afterPageRename`, `afterPageDelete`). It reloads the page with the app router after a rename.
  - Before going to the Areas page it leaves the sentence in the tab's `sessionStorage`; the Areas page's status line reads it once and removes it. The sentence carries the time it was left and is dropped unsaid after 30 seconds, so an interrupted move (Back, or a redirect to sign-in) can't announce a delete much later. Without storage the list still shows what is saved.
  - `area-notice.test.ts` covers the hand-off with a stand-in for the tab's storage; the focus moves and the reload after a rename have no automated test (the repo has no browser test tool) and were checked by hand in a browser.
- **Save button** (`app/areas/save-area-form.tsx`): a client component whose press opens the add-place sheet. Without JavaScript it posts the place name and point as hidden fields; the server action checks them again, and so does the API.
- **Forecast page:** `app/forecast/page.tsx` asks for the saved areas when it starts, and `app/areas/save-area.tsx` streams in the button, or Rename and Delete for a saved area (picked as the heading picks it, with the link's area id), so the forecast never waits on them. A point counts as saved when it is within 0.00001 degrees of an area.
- **Sign-in:** the return path may now be `/areas` or `/areas?…` as well as `/forecast?…`, and a sign-in without one goes to `/areas` ([ADR-0070](../architecture/adr/0070-areas-dashboard-after-sign-in.md)).
- Tests: `app/areas/compare.test.ts` (sorting, the saved sort, the lead sentence, cell words), `app/areas/areas-table.test.tsx` (columns, `aria-sort`, placeholders, failed rows, the phone buttons, no Rename or Delete on the page), `app/areas/areas.test.tsx` (rules, rows, states, the save button, the forecast page's Rename and Delete, 360 px rules), `app/areas/area-notice.test.ts` (the delete sentence handed to the Areas page), `app/areas/page.test.tsx` (page, actions, sign-in redirect, Save this area and Rename and Delete on the forecast page, against a fake API), `app/page.test.tsx` (the home page's redirect), `lib/areas-client.test.ts` (including PATCH and DELETE), and the sign-in and shell tests.
