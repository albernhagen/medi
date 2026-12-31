# Kept pages

How the installed app shows the last Areas page and forecasts with no signal (MEDI-651, [ADR-0328](../adr/0328-kept-pages-on-the-device.md)). What a person sees is in [install-as-app.md](../../features/install-as-app.md#with-no-signal).

- **`apps/web/public/sw.js`**, the service worker, handles page loads, the router's requests for page data, and the app's own files. Everything else goes straight to the network.
  - Stores: `medi-pages` (private pages) and `medi-files` (scripts, styles, fonts, icons). `medi-files` is also the switch: without it nothing is kept.
  - Work on the stores runs one piece at a time, and a counter goes up when the pages are deleted, so a page still loading for the old session is never kept.
  - A page is kept only when it is a 200, came whole, says whose session it is for, carries a mark, and all its files are in the store. Files no kept page names are dropped, but for the newest 60.
- **The mark** (`lib/kept-pages-mark.tsx`) is a hidden element: `areas <ids>`, `areas-failed <ids>` when no row loaded, or `forecast <id>`. A page whose list or forecast didn't load has none. The ids also tell the worker which areas were deleted.
- **A kept page** is the same HTML with `data-kept` (its load time) on `<html>`, and `data-kept-slow` when the network was only slow. `lib/kept-pages-browser.ts` reads them. Data from the network, by a refresh or a move, takes them off, and the banner goes.
- **Slow, with nothing kept:** the worker goes on waiting for the network. It shows "wasn't loaded on this device before" only when the network fails, at once or after the wait.
- **A redirect** of Areas or a forecast can only be to sign-in, so it deletes every kept page, also when it comes too late for the browser to follow. A new redirect on those two addresses needs a change in `sw.js`.
- **An address with another view** of a kept forecast redirects to the kept one's own address, so the page, its tab and its address agree.
- **Avalanche ratings:** `glanceAt` (`app/areas/glance.ts`), `zonesAt` (`app/areas/areas-map.ts`) and `app/forecast/while-valid.tsx` give each part as it stands once its time has passed. Those times come from the API's `expiresAt` and `validUntil`. A rating with no time counts as over.
- **A later day, before that time has passed:** the page's "today" is over at midnight in the area's time zone. `glanceAt` then moves each row's days up by one, so yesterday's "Tomorrow" is "Today", and drops the "Good snow" tag, as the API does after midnight. `WhileSameDay` (`lib/kept-pages-view.tsx`) takes "Today" and "Tomorrow" off the forecast page's dated headings, and hides the danger beside the Avalanche link and the AI summary. `zonesAt` drops every rating on the map; zones have no time zone, so it goes by the device's date.
- **Tests:** `lib/kept-pages-worker.test.ts` runs the real worker on stand-ins, `lib/kept-pages.test.tsx` has the rules and the page's parts, and `e2e/kept-pages.spec.ts` runs it all in Chromium.
