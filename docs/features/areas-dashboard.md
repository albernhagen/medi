# Areas dashboard

`/areas` lists a signed-in user's saved areas and has a form to add one (MEDI-97). It is the first page after sign-in. It replaces the old empty state that said Medi couldn't save areas yet. The API it calls is in [saved-areas.md](saved-areas.md).

## Product

- **After sign-in** without a page to go back to, the browser opens `/areas`. With one, such as a forecast (MEDI-95), it goes back there as before. A signed-out visitor who opens `/areas` goes to sign in, then back to the dashboard.
- **The list:** one row per area, oldest first: its name, the place the API found for its point (a road, trail or peak, such as "Mesa Lake Shore Trail") when there is one, and its coordinates. The whole row links to `/forecast?latitude=…&longitude=…`. Under the list: "3 of 25 areas."
- **No areas:** "No areas yet", with a sentence that points to the add form.
- **The list didn't load** (API or database down): "Your areas didn't load", announced as an alert. The empty state never shows then.
- **The add form:** a name and a latitude and longitude, checked with the home page's coordinate rules. While it saves, the button reads "Saving…" and can't be pressed again: the first lookup of a new point can take several seconds. After a save the new area is in the list, also after a reload, and the form says "Saved Mesa Lakes."
- **A refused area** keeps what was typed and says why, next to the field it is about:
  - a name that is empty or over 60 characters, or has a control character: under the name;
  - a point outside the US and Canada (`not_covered`) or out of range: under the point;
  - 25 areas already (`area_limit`), or no clear answer from the API: above the button. Then the area may have been saved, so the message says to check the list, and the list is read again.
- **Navigation:** the Areas item opens `/areas` and is marked there.
- **Save this area:** a forecast page for a point that isn't saved shows a "Save this area" link under the summary. It opens `/areas?latitude=…&longitude=…#area-name`, the form with the point filled in and the cursor in the name field. When the saved areas can't be read, the forecast page shows as before, without the link.
- The page fits a 360 px screen with no sideways scrolling, also with a 60-character name: names, places and form text wrap.

To check it: `docker compose up --build`, sign in at http://localhost:3000/sign-in (you land on `/areas`), add "Mesa Lakes" at 39.11539, -107.6584, reload, open the row, then try 48.85, 2.35 (refused: not covered).

## Architecture

- **Domain** (`apps/web/app/areas/areas.ts`): the `ApiArea` shape, the `AreasSource` port (`listAreas`, `createArea`), the add form's checks (`addArea`, `checkName`), the sentence for each refusal and the links. No Next.js or network code.
- **Adapter** (`apps/web/lib/medi-api-client.ts`): `listAreas` (GET `/areas`, 10-second timeout) and `createArea` (POST `/areas` as JSON, 20-second timeout) on the same client as the forecast, with the session's token. The API's answer is untrusted: every field is checked, names and places are at most 200 characters, and a list of over 100 areas or with one odd area counts as not loaded.
- **Entry points:** `app/areas/page.tsx` renders the dashboard on the Next.js server; `app/areas/actions.ts` is the add form's server action, which refreshes `/areas` after a save. `app/areas/load.ts` reads the session cookie and turns a missing or refused session into a redirect to `/sign-in?next=/areas`. The browser never calls the API (ADR-0032).
- **Form** (`app/areas/add-area-form.tsx`): a client component with React's `useActionState`, so it shows the pending state and keeps the typed values; it also posts without JavaScript.
- **Forecast page:** `app/forecast/page.tsx` asks for the saved areas when it starts, and `app/areas/save-area.tsx` streams the link in, so the forecast never waits on it. A point counts as saved when it is within 0.00001 degrees of an area.
- **Sign-in:** the return path may now be `/areas` or `/areas?…` as well as `/forecast?…`, and a sign-in without one goes to `/areas` ([ADR-0070](../architecture/adr/0070-areas-dashboard-after-sign-in.md)).
- Tests: `app/areas/areas.test.tsx` (rules, rows, states, form, link, 360 px rules), `app/areas/page.test.tsx` (page, action, sign-in redirect, Save this area on the forecast page, against a fake API), `lib/areas-client.test.ts`, and the sign-in and shell tests.
