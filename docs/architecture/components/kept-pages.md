# Kept pages

How the installed app shows the last Areas page and forecasts with no signal (MEDI-651, [ADR-0328](../adr/0328-kept-pages-on-the-device.md)). What a person sees is in [install-as-app.md](../../features/install-as-app.md#with-no-signal).

- **`apps/web/public/sw.js`**, the service worker, handles page loads, the router's requests for page data, and the app's own files. Everything else goes straight to the network.
  - Stores: `medi-pages` (private pages) and `medi-files` (scripts, styles, fonts, icons). `medi-files` is also the switch: without it nothing is kept.
  - Work on the stores runs one piece at a time, and a counter goes up when the pages are deleted, so a page still loading for the old session is never kept.
  - A page is kept only when it is a 200, came whole, says whose session it is for, carries a mark, and all its files are in the store. Files no kept page names are dropped, but for the newest 60.
- **The mark** (`lib/kept-pages-mark.tsx`) is a hidden element: `areas <ids>`, `areas-failed <ids>` when no row loaded, or `forecast <id>`. A page whose list or forecast didn't load has none. The ids also tell the worker which areas were deleted.
- **A kept page** is the same HTML with `data-kept` (its load time) on `<html>`, and `data-kept-slow` when the network was only slow. `lib/kept-pages-browser.ts` reads them. Data from the network, by a refresh or a move, takes them off, and the banner goes.
- **An address with another view** of a kept forecast redirects to the kept one's own address, so the page, its tab and its address agree.
- **Avalanche ratings:** `glanceAt` (`app/areas/glance.ts`), `zonesAt` (`app/areas/areas-map.ts`) and `app/forecast/while-valid.tsx` give each part as it stands once its time has passed. Those times come from the API's `expiresAt` and `validUntil`. A rating with no time counts as over.
- **Tests:** `lib/kept-pages-worker.test.ts` runs the real worker on stand-ins, `lib/kept-pages.test.tsx` has the rules and the page's parts, and `e2e/kept-pages.spec.ts` runs it all in Chromium.
