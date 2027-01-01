# Web portal

The Next.js app in `apps/web`: what stands in front of every page, the frame round each page, and how the forecast page loads.

## In front of every page

A check in front of every route sends a visitor without a session to `/sign-in` ([ADR-0143](../adr/0143-the-whole-web-portal-needs-sign-in.md)). The home address goes to `/welcome` instead.

A web app manifest and icons, open without a session, let people install the portal as an app ([ADR-0212](../adr/0212-install-as-app.md), [feature](../../features/install-as-app.md)).

A service worker, `/sw.js`, also open without a session, shows phone notifications and opens Medi when one is tapped ([ADR-0303](../adr/0303-service-worker-for-phone-notifications.md), [feature](../../features/phone-notifications.md)). In the installed app it also keeps still copies of the last Areas page and forecasts, and shows them when the network fails or takes over 5 seconds ([ADR-0334](../adr/0334-kept-pages-on-the-device.md), [feature](../../features/offline-pages.md)). The front check names the session's account in a header, so the worker deletes one account's pages before another's show.

`/welcome` is the one public page, a static marketing page ([ADR-0243](../adr/0243-public-marketing-page.md)): it uses only sample data kept in the repo, gets no cookie, and calls neither the API nor an outside host ([feature](../../features/welcome-page.md)). `/robots.txt` blocks nothing, and every other page says `noindex`.

Five addresses only Claude calls, such as `/mcp`, are open too: the web server passes them on to the API without reading a session or a cookie, and limits the calls that fail from one address ([ADR-0343](../adr/0343-connect-claude-through-the-web-server.md), [feature](../../features/mcp-connection.md)).

The same check sends an enforced content security policy on every answer: scripts only from Medi or with a fresh per-request nonce, and no outside host but `tiles.openfreemap.org` for the Areas map's tiles and fonts, `elevation-tiles-prod.s3.amazonaws.com` for its shaded terrain, and `accounts.google.com` as the sign-in form's redirect; the form on `/connect` may also end at Claude's own hosts or at an app on the person's computer ([ADR-0169](../adr/0169-content-security-policy.md), [ADR-0180](../adr/0180-terrain-tiles-host.md), [security](../../security/content-security-policy.md)).

The browser never calls the API ([ADR-0032](../adr/0032-web-calls-api-from-the-server.md), [ADR-0051](../adr/0051-live-forecast-point-in-the-address.md), [feature](../../features/live-forecast.md)).

## App shell

The root layout wraps every page in an app shell: a top bar with the search box on signed-in pages, navigation (a bottom bar on phones) and a light/dark switch whose choice stays in the browser's localStorage ([feature](../../features/app-shell.md)).

## Forecast page

The header's place search, an area on the Areas page or a link opens `/forecast?latitude=…&longitude=…`; the home page goes to `/areas` (MEDI-311, MEDI-413). The Next.js server renders the forecast from the API's `GET /weather/forecast` at `MEDI_API_URL`.

The page is eight views of that one address, chosen by its `view` parameter: Overview, Charts, Avalanche, Discussion, Tomer, Snowpack, Maps and History. One list, `forecast/page-sections.ts`, says which view has each section. The server renders one view and calls the API only for what it shows, plus what the sub nav needs: the avalanche forecast for its danger, and a Canadian point's town forecast and a saved area's video summary, which say if there is a Discussion and a Tomer tab ([ADR-0262](../adr/0262-area-page-as-five-views-of-one-address.md), [ADR-0315](../adr/0315-forecasters-have-their-own-area-page-tabs.md), [feature](../../features/area-views.md)).

Maps draws NOAA's snow and the snow stations on the Areas map's own base map. Its code loads only with the view, and the browser then asks three routes of the web server, which pass the API's `GET /snow/map` and `GET /snow/stations/map` on ([ADR-0938](../adr/0938-maps-view-and-its-web-routes.md), [feature](../../features/area-maps.md)).

In Discussion, for a point outside Canada, it calls `GET /weather/discussion` and streams the NWS discussion into its own section, so that call never holds up the forecast ([feature](../../features/live-discussion.md)).

Charts calls `GET /weather/probabilities` once the forecast is in and streams the answer into the snow field, whose Models and Probability switch turns on when the answer arrives ([feature](../../features/probability-view.md)).

A link from search also carries the place's `name`, which heads the page and names a new area unless the point is already saved ([feature](../../features/link-place-name.md)).

The live forecast page draws every model's snow, temperature, water and wind in plain SVG, with a snow stake that reads each model at a chosen hour, which the reader can [pin](../../features/pin-chart-time.md) ([ADR-0041](../adr/0041-forecast-charts-in-plain-svg-with-a-snow-stake.md)).
