# Pages with no connection

With no signal, the installed app opens on the last Areas page and forecasts it loaded, marked with their age (MEDI-651, [ADR-0334](../architecture/adr/0334-kept-pages-on-the-device.md)). It works in Medi opened from its own icon ([install-as-app.md](install-as-app.md)), not in a browser tab. Security: [install-as-app.md](../security/install-as-app.md).

One in, one out: it replaces the phone's own error screen for Areas and saved areas' forecasts. The store on the device is new, and nothing could go for it: the service worker kept nothing before.

## Product

- An area's [Maps view](area-maps.md) isn't kept, because a map's pictures aren't (MEDI-811).
- **What is kept:** the last Areas page, and for each saved area the last copy of each view you opened (Overview, Charts, Avalanche and so on). There is nothing to turn on. A place that isn't saved, Alerts and every other page are not kept, and neither are map tiles.
- **When a copy shows:** only when Medi can't be reached, or hasn't started to answer within 5 seconds.
- **The line at the top** says "No connection. Showing the forecast loaded Tue 6:55 PM.", in the phone's time zone. When the connection is slow and not gone it says "Slow connection." A copy 6 days old or more has the date too. On a later day the line says which day "Today" is on the page.
- **What works:** links between kept pages, the Areas table's column buttons, and parts that open, such as "Read the full forecast". Search, Refresh, Manage, the elevation switch, the map, the [places to pick a first area from](official-places-picker.md) and the buttons and form of the [notes on the models](model-notes.md) are left out. Charts stand still.
- **Avalanche danger:** once the center's forecast is past its valid time, the copy shows "No new avalanche forecast since Mon, Dec 28" and no rating, colour, center's text or AI summary. That happens on a page already open, too. An avalanche warning stays, as it does on the live page: it can outlast the forecast.
- **A page not loaded on this device before** shows Medi's own "No connection" page, with a link to the kept Areas page. The Forecast link opens the last forecast loaded.
- **When the connection is back** the live page loads by itself, or press **Try again**.
- **Sign out deletes every copy.** So does a session that ends, another account signing in, and 30 days. When Medi can't reach Google to renew the sign-in, the copies stay: the session hasn't ended. Deleting an area deletes its copies when Areas next loads.

A forecast isn't replaced by one that didn't load: neither when the weather forecast failed nor when the avalanche forecast did. Areas isn't replaced when the list failed, or when no row has its numbers because the weather or avalanche forecast failed or Medi reached its weather data limit for the day.

### Check it on a phone

1. In the installed app, open Areas, then a saved area, then its Avalanche view. Wait a second on each.
2. Turn on airplane mode. Close the app and open it from its icon. Areas shows with the line at the top.
3. Open the area and its Avalanche view. Both show, with their own times.
4. Turn airplane mode off. The live page comes back within half a minute.
5. Sign out, turn airplane mode on and open the app. It shows "No connection" and none of your areas.

## Architecture

All in `apps/web`. No API change and no new package.

- **Server:** `app/shell/kept-page.tsx` waits for everything the page streams in, then sends the client part last. The page says what the copy is (`facts`) and whether it is worth keeping. `proxy.ts` puts `x-medi-account` on every answer: the account's hash, `none` without a session, or `unknown` when only the refresh cookie is there because the renewal didn't answer. `x-medi-renewed` marks an answer whose request just got a new session, so a visit to sign-in then doesn't mean the API refused it.
- **Page:** `app/shell/keep-page.tsx` waits a second for React to draw the last parts, then `lib/kept-pages.ts` makes the copy (`copyPage`) and posts it to the worker. `LEFT_OUT` lists what a copy leaves out. A browser tab posts only the saved areas' ids, because on Android it shares its store with the installed app.
- **Valid times:** `components/until-expiry.tsx` marks what goes when the avalanche forecast ends, with the sentence that takes its place. The copy holds each marked part apart from the page's text.
- **Worker:** `public/sw.js` stores the copies with the styles and fonts they use, in one cache, `medi-kept-1`, and answers page requests. It looks at three kinds of request: pages, the app's own data loads (only to notice that a session ended) and built files. It leaves Google's sign-in routes alone.
- **Which copy:** an address with a point needs a copy for that point; the area's id picks between two areas there. A view or an elevation the address names must match. With no view named, Overview, else the newest view kept. `/forecast` with no point is the newest forecast.
- **An answer after a kept page showed:** nobody opens it, so the worker looks at where it leads. It follows a redirect once, and reads the page for Next.js's own redirect to sign-in, which is how `/areas` and `/forecast` answer when the API refuses the session.
- **Order:** work on the store runs one piece at a time, and an answer asked for before a sign-out is ignored after it.
- Tests: `lib/kept-pages-worker.test.ts` (the real worker on a stand-in network, store and clock), `lib/kept-pages.test.ts` (what the page sends), `app/shell/kept-page.test.tsx` (which loads are kept), `app/shell/keep-page.test.tsx` (when), `proxy.test.ts` (the header), `e2e/offline-pages.spec.ts` (all of it in a real browser).
