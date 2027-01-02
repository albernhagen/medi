# Refresh a page's data

The Areas page and the forecast page say when their data was loaded, have a Refresh button, and load their data again by themselves when someone comes back to them after more than 15 minutes (MEDI-647). Phones keep an [installed app](install-as-app.md)'s page alive for days and an iPhone's installed app has no way to reload, so last night's forecast used to still be there in the morning. It works the same in a browser tab.

One in, one out: the line and its button replace the "Fetched 9:05 AM MST" line on the Areas page.

## Product

- **The line** is under the heading of the Areas page, and of a forecast page that has no forecast to show: "Updated 6:55 AM", "Updated yesterday 6:55 PM", or "Updated Mon, Dec 28, 6:55 PM" for older data, in the viewer's own time zone. It is when this page was loaded. A forecast page with a forecast has no such line: its header says when [the weather forecast is from](forecast-freshness.md) (MEDI-756), and a refresh brings that time up to date. On Areas the number of areas follows the time.
- **Refresh** loads the page's data again. On a saved area's forecast it is inside Manage; when Manage is closed, the note about why it didn't load has a Refresh button of its own. While it does, the button reads "Refreshing…" and a press does nothing.
- **Coming back** to a page whose data is more than 15 minutes old loads it again, once. At 15 minutes or less nothing happens. A page that stays in view doesn't load again by itself.
- **What stays:** the scroll position; the range of days, open and closed charts and the model family the likely range is based on; the hidden models, unless another device saved a newer choice to the account; and the snow stake's date and hour, pinned or not. When that hour is no longer in the forecast, the stake goes where it starts on a new page, with no pin. The season chart's date stays only while its marker is shown: a mouse over the chart, the keyboard's focus in its block, or a finger's or the slider's choice not yet tapped or clicked away (MEDI-819). Otherwise the chart reads the latest reading. An open snow station stays open and its 30 days are loaded again. On Areas, the sort, the column group and the chosen area.
- **An open form** (the add-place sheet, Rename, or Edit elevations) stops both. Refresh then says "Save or cancel the open form first." Closing the form doesn't start a reload.
- **No connection:** the page stays as it is and says so. It loads once when the connection is back, if the page is still in view.
- **Medi can't be reached** though the phone says it is online (it just woke, or Medi is down): the page stays as it is and checks again after 2, 5, 10, 20 and 30 seconds while it is in view, then loads once Medi answers. After the last check it says to press Refresh.
- **A reload that failed** or met the [rate limit](rate-limit.md) shows the page's own message. The line then says "Tried 6:55 AM", the Refresh button stays, and nothing tries again by itself.
- **After a new release of Medi**, the first reload is a full page load, because the browser needs the new code. The choices kept on the device stay; the scroll position and the stake's hour don't.

To check it: open a forecast, move the stake, scroll down, and set the computer's clock 20 minutes ahead. Switch to another tab and back. The button says "Refreshing…" once, and the page doesn't move.

## Architecture

- **Rules** (`apps/web/app/reload/reload.ts`): `answerReload` decides from the data's age, an open form, a running reload, the connection and whether the page is in view. `loadedText` words the time. Plain functions.
- **The line** (`app/reload/data-age.tsx`, `DataAge`): a client component. Its state is `useReload`, which the forecast's header (`forecast/area-head.tsx`) also uses. It listens to `visibilitychange`, `pageshow` and `online`, and calls Next.js's `router.refresh()` in a React transition, so the old page stays, with its scroll position and component state, until all the new data is in. That wait also covers the parts that stream in late.
- **Before a refresh** it asks for `/icon.svg` (a `HEAD` request, no API call), because Next.js answers a refresh that can't be sent, or that gets a server error, by leaving for an error page. Any answer but a success counts as not reached. `retryAfterMs` in `reload.ts` holds the waits between checks; there are at most five after a press or a return, and only the check is repeated, never a reload.
- **Open forms** (`app/reload/open-forms.ts`): each form that holds typing calls `useOpenForm`. A new form of that kind must too.
- **The stake** (`app/forecast/charts.tsx`, `hourAfterReload` in `stake.ts`): the charts count hours from the first one, which moves to another day overnight, so the stake is moved to the same date and hour.
- **The likely range** (`app/forecast/streamed-panel.ts`) can arrive after the new hours. While the hours differ from the ones the range on the page was made for, the charts show it as loading. New data also drops what "Try again" brought, or is still waiting for (`range-retry.ts`).
- **State taken from the data** doesn't follow a reload by itself. The station table (`nearby-view.tsx`) drops its kept depths when its rows change, and the season chart keeps a picked date only while its marker is shown.
- The server renders the time in UTC and says so, since it doesn't know the viewer's zone; the browser replaces it. Without JavaScript the button is hidden.
- A reload makes the same API requests as opening the page ([rate-limit.md](rate-limit.md)).
- Tests: `app/reload/reload.test.ts` (the rules and the words), `app/reload/data-age.test.tsx` (events, presses, forms, connection, with a stand-in for the router), `app/forecast/reloaded-charts.test.tsx` (the charts' choices, the stake, the likely range and the season chart), `app/forecast/nearby-view.test.tsx` (an open station). The scroll position has no automated test: the [browser tests](browser-tests.md) open the pages but never reload their data.
