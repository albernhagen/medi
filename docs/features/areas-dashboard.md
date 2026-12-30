# Areas dashboard

`/areas` lists a signed-in user's saved areas and has a form to add one (MEDI-97). It is the first page after sign-in. It replaces the old empty state that said Medi couldn't save areas yet. The API it calls is in [saved-areas.md](saved-areas.md).

## Product

- **After sign-in** without a page to go back to, the browser opens `/areas`. With one, such as a forecast (MEDI-95), it goes back there as before. A signed-out visitor who opens `/areas` goes to sign in, then back to the dashboard.
- **The list:** one row per area, oldest first: its name, the place the API found for its point (a road, trail or peak, such as "Mesa Lake Shore Trail") when there is one, its coordinates, and today's snow, wind and avalanche danger ([area-glance.md](area-glance.md), MEDI-135). The whole row links to `/forecast?latitude=…&longitude=…&area=<id>`, so the forecast page is headed with the area's name ([forecast heading](forecast-heading.md)). Under the list: "3 of 25 areas."
- **No areas:** "No areas yet", with a sentence that points to the add form.
- **The list didn't load** (API or database down): "Your areas didn't load", announced as an alert. The empty state never shows then.
- **The add form:** a name and a latitude and longitude, checked with the forecast form's coordinate rules. While it saves, the button reads "Saving…" and can't be pressed again: the first lookup of a new point can take several seconds. After a save the new area is in the list, also after a reload, and the form says "Saved Mesa Lakes."
- **A refused area** keeps what was typed and says why, next to the field it is about:
  - a name that is empty or over 60 characters, or has a control character: under the name;
  - a point outside the US and Canada (`not_covered`) or out of range: under the point;
  - 25 areas already (`area_limit`), or no clear answer from the API: above the button. Then the area may have been saved, so the message says to check the list, and the list is read again.
- **Rename (MEDI-98):** each row has a Rename button beside the link. It turns the name into a field with Save and Cancel; Escape cancels. A refused name (empty, over 60 characters, a control character) stays in the field with the reason under it. With no clear answer from the API the field stays too, and the row says that Medi couldn't confirm the rename. The list is read again, because the name may have changed.
- **Delete (MEDI-98):** a Delete button asks in the row, "Delete Mesa Lakes? This can't be undone.", with Delete and Cancel (Escape cancels). It doesn't use the browser's confirm window. There is no undo.
- **Already gone:** if the area no longer exists (404), the list is refreshed and a line under the list says "Mesa Lakes was already gone."
- **No clear answer on a delete** (timeout or 5xx): the line says Medi couldn't confirm the delete, and the list is read again so it shows what is saved. It never says nothing changed.
- **Buttons and names:** the buttons sit beside the row's link, never inside it. Each one's name includes the area's, such as "Rename Mesa Lakes" and "Delete Mesa Lakes". They are at least 44 px high and wrap on a 360 px screen.
- **Keyboard and screen readers:** after Save or Cancel, focus returns to the row's Rename button; after Cancel on a delete, to its Delete button; opening the confirmation focuses Cancel. After a delete (or a 404) focus goes to the next row's Rename button, else the previous row's, else the "Areas" heading. With no clear answer to a delete, focus stays on the row while it is there. A status line under the list announces each result, also when the last area goes. Rename and Delete need JavaScript; the add form still works without it.
- **Navigation:** the Areas item opens `/areas` and is marked there.
- **Save this area:** a forecast page for a point that isn't saved shows a "Save this area" link under the summary. It opens `/areas?latitude=…&longitude=…#area-name`, the form with the point filled in and the cursor in the name field. When the saved areas can't be read, the forecast page shows as before, without the link.
- The page fits a 360 px screen with no sideways scrolling, also with a 60-character name: names, places and form text wrap.

To check it: `docker compose up --build`, sign in at http://localhost:3000/sign-in (you land on `/areas`), add "Mesa Lakes" at 39.11539, -107.6584, reload, open the row, then try 48.85, 2.35 (refused: not covered).

## Architecture

- **Domain** (`apps/web/app/areas/areas.ts`): the `ApiArea` shape, the `AreasSource` port (`listAreas`, `createArea`, `renameArea`, `deleteArea`), the add form's checks (`addArea`, `checkName`), the row actions (`renameSaved`, `deleteSaved`, which answer `done`, `gone`, `refused` or `unconfirmed`) and their sentences, the sentence for each refusal and the links. No Next.js or network code.
- **Adapter** (`apps/web/lib/medi-api-client.ts`): `listAreas` (GET `/areas`, 10-second timeout) and `createArea` (POST `/areas` as JSON, 20-second timeout), `renameArea` (PATCH `/areas/{id}`) and `deleteArea` (DELETE, 204 with no body), each with a 10-second timeout, on the same client as the forecast, with the session's token. The API's answer is untrusted: every field is checked, names and places are at most 200 characters, and a list of over 100 areas or with one odd area counts as not loaded.
- **Entry points:** `app/areas/page.tsx` renders the dashboard on the Next.js server; `app/areas/actions.ts` has the add form's server action and the rows' `renameAreaAction` and `deleteAreaAction`; each refreshes `/areas` after an answer, except a refused name. An id that isn't letters, digits, `_` or `-` (1 to 100) never reaches a URL. `app/areas/load.ts` reads the session cookie and turns a missing or refused session into a redirect to `/sign-in?next=/areas`. The browser never calls the API (ADR-0032).
- **Rows** (`app/areas/area-rows.tsx`): a client component that holds each row's mode (view, edit, confirm), its focus moves and the status line. The server actions are passed in from `page.tsx`, and so is each row's line of today's conditions, rendered and streamed on the server (`app/areas/area-glance.tsx`).
- **Form** (`app/areas/add-area-form.tsx`): a client component with React's `useActionState`, so it shows the pending state and keeps the typed values; it also posts without JavaScript.
- **Forecast page:** `app/forecast/page.tsx` asks for the saved areas when it starts, and `app/areas/save-area.tsx` streams the link in, so the forecast never waits on it. A point counts as saved when it is within 0.00001 degrees of an area.
- **Sign-in:** the return path may now be `/areas` or `/areas?…` as well as `/forecast?…`, and a sign-in without one goes to `/areas` ([ADR-0070](../architecture/adr/0070-areas-dashboard-after-sign-in.md)).
- Tests: `app/areas/areas.test.tsx` (rules, rows, states, form, link, 360 px rules), `app/areas/page.test.tsx` (page, action, sign-in redirect, Save this area on the forecast page, against a fake API), `lib/areas-client.test.ts` (including PATCH and DELETE), and the sign-in and shell tests.
