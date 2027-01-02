# Alerts page

The Alerts page at `/notifications` is where a person chooses, for each saved area, what Medi tells them and whether by email or phone (MEDI-585). It shows and saves the [alert choices](alert-choices.md). Security: [notifications-page.md](../security/notifications-page.md).

One in, one out: adds one screen and one navigation item. Nothing goes, because the choices had no other home.

## Product

- **Reached** from "Alerts" in the main navigation, and from "Alerts" inside Manage on a saved area's forecast page, which opens the page at that area (`/notifications?area=<area id>`): opened and scrolled into view. An id that isn't one of the person's areas opens nothing.
- **Signed out**, the page goes to sign-in and comes back to the same address.
- **Each area is a row:** its name and its choices in words, such as "Email: morning summary. Phone: danger 4 High or above, avalanche warnings", or "No alerts".
- **Opening a row** shows the six alerts, each with an Email and a Phone checkbox: Morning summary, Avalanche danger at or above a level (3 Considerable, 4 High or 5 Extreme), Avalanche warning, New avalanche forecast, Snow in the next 24 hours (at least 1 to 36 inches, written in centimetres for an account on [metric](length-units.md#product)) and Weather warning. What each means and its default is in [alert-choices.md](alert-choices.md).
- **Saving happens on each change.** A line under the area reads "Saving…", then "Saved." or why it didn't save. It stays at the foot of the screen while a long area scrolls, and shows when the area is closed. A failed save puts the page back to the choices that are really saved. When Medi can't read those either, it shows the last ones it knows and says to reload.
- **"Use these for all my areas"** asks first, then gives every saved area this area's choices. All areas change or none does. It shows only with two areas or more. An area saved later starts with the defaults.
- **No saved areas:** the page says so and links to the Areas page to add one.
- **"This device"** at the top turns on notifications for the phone or computer in use, sends it a test and lists the person's devices (MEDI-588, [phone-notifications.md](phone-notifications.md)). While no device is on, each open area says to turn on notifications on a phone first.
- **"Morning email"**, under it, sets when the daily email comes, its time zone and how long it waits for an avalanche forecast (MEDI-780, [morning-email-time.md](morning-email-time.md)).
- It needs JavaScript, and says so without it.

To check it, run the local stack ([local-dev runbook](../runbooks/local-dev.md)), sign in, save two areas and open Alerts at 360 px and 1280 px wide, in both themes. Change a checkbox, reload, and it is still there. Stop the `api` container and change another: the page says it couldn't confirm the save and puts the checkbox back.

## Architecture

All in `apps/web/app/notifications/`, on the API routes of MEDI-582. No API change, stored data or package.

- `alerts.ts` has the rules, with no React or network: the choices' types, the `AlertChoicesSource` port, the check of every choice from the API or the browser (`readAlertChoices`), the words, and what a save came to (`saveChoices`, `saveChoicesForAll`). After a save with no clear answer it reads the choices again: if the new ones are there, it saved.
- `lib/medi-api-client.ts` implements the port.
- `page.tsx` reads the saved areas (for their names), the choices, the email's times and the account's units at the same time. If an area has no choices in the answer, the page says the alerts didn't load rather than leave the area out.
- `actions.ts` has the server actions, two for the alerts and one for the email's times. They revalidate nothing: the answer holds what is saved, and a page load that failed after a save would take away the list and the line about that save.
- `alerts-list.tsx` is the client component. `alerts-session.ts` holds its choices and runs its saves, outside React, for as long as the browser keeps the page the server sent. After Back, Next.js shows that same page without asking the server, so the list goes on from what was saved, or is still saving, rather than from the choices the page was loaded with. A page loaded again starts from the server's answer. Choosing other units in the footer draws the page again under the open list (MEDI-901); unless the areas changed, the list keeps what it shows for an area with a save running or waiting, and takes the server's choices for every other.
- Saves run one at a time. Each sends all of an area's choices, because the API's `PUT` replaces them all, so changes made while one runs go together in the next.
- A new alert type in the API must be added to `ALERTS` and `AlertChoices` in the same release, or saving here sets it back to its default ([ADR-0250](../architecture/adr/0250-alert-choices-on-the-area.md)).
- Two tabs open on one area: the last change wins, with that tab's choices for the whole area.
- Tests: `alerts.test.ts` (words, checks, outcomes), `page.test.tsx` (the page against a fake API that keeps what it is sent), `lib/notifications-client.test.ts` (the routes), and in the [browser tests](browser-tests.md) the `alerts` screens, which check sideways scroll and that every control is at least 44 px tall, and `alerts-back.spec.ts`, which saves a change, leaves and presses Back.
