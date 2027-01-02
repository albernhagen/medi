# Browser tests

Playwright opens Medi's main screens in Chromium at phone and desktop size on every PR, checks that each one works, and saves a full-page screenshot of it (MEDI-523). The required `e2e` check runs it: `.github/workflows/e2e.yml` runs `playwright test` in every folder with a Playwright config, and `apps/web` has one.

One in, one out: adds no screen, setting, store or endpoint. It replaces opening the main screens by hand to see whether a change broke one.

## What runs

| Screen                 | Address                                                          | Theme          | Screenshot                                      |
| ---------------------- | ---------------------------------------------------------------- | -------------- | ----------------------------------------------- |
| Sign-in                | `/sign-in`, signed out                                           | Light          | `sign-in`                                       |
| Areas                  | `/areas`                                                         | Light and dark | `areas`, `areas-dark`                           |
| Alerts                 | `/notifications`, open at one area                               | Light and dark | `alerts`, `alerts-dark`                         |
| US forecast            | `/forecast` at Red Mountain Pass, Colorado                       | Light and dark | `forecast-us`, `forecast-us-dark`               |
| Canadian forecast      | `/forecast` at Rogers Pass, British Columbia                     | Light          | `forecast-canada`                               |
| Connect Claude to Medi | `/connect`, for Claude's website and for an app on this computer | Light and dark | `connect`, `connect-app`, and both with `-dark` |
| Connect Claude         | `/connect-claude`                                                | Light and dark | `connect-claude`, `connect-claude-dark`         |

Each opens at 360 by 800 (`phone`) and 1280 by 900 (`desktop`), and its screenshot is named `<screen>-<size>.png`.

The Areas table's column buttons (Snow, Safety, Weather, Wind and Snowpack) are each pressed too, in light, dark and metric (MEDI-899) at both sizes: the headings must match, and neither the page nor the table's box may scroll sideways. Each press has a screenshot, such as `areas-weather-dark-phone.png`.

The phone's [pinned column headings](areas-dashboard.md) (MEDI-990) are checked at 360 and 390 px, and at 390 px with a 47 px top safe area, on a list of 8 areas (the made-up session `many-areas`). Scrolled, the headings stay at the top, line up with the numbers in every group, sort when pressed, let nothing show through, and hide no focused link or button, including "Area" reached with Shift+Tab. Each saves what the screen shows, such as `areas-pinned-390-47.png` and `areas-pinned-area-390-47.png`. A run saves 68 screenshots in all.

On the phone, Areas shows its list or its map ([List and Map switch](areas-dashboard.md)). The test presses Map, checks that the map loads, then goes back to List for the screenshot.

The two forecast screens open the area page's first view, Overview, which has no map. `area-nav.spec.ts` opens the [other views](area-views.md) at 360 and 390 px wide, to check the sub nav above them (MEDI-757): one row that scrolls, the current tab in view, names on one line, targets of 48 px, no name moving when the danger rating comes late, and the current tab's bar at 200% text size. The stand-in API holds the avalanche forecast back 2.5 seconds for the made-up session `slow-danger`.

It also presses the tabs at 390 px on a touch screen while the API is slow (MEDI-922): the tab is marked and the old view gone within 200 ms, one late answer doesn't hold back the others, and the last of two quick presses wins. With the weather and the avalanche forecast each 3 seconds late, Overview and Avalanche must show the danger within 4.5 seconds of the press (MEDI-945). Back, Forward, the pinned bar, a failed load and no connection are covered too. A test makes its own session's answers late, all or some, with `PUT /test/delays` on the stand-in API. It saves `area-nav-loading` and `area-nav-together` screenshots in `test-results/`.

The check fails when a screen:

- lacks its `h1`, or never finishes loading a part of the page;
- scrolls sideways;
- has a control under 44 px tall, on the Alerts page and the two pages that connect Claude (`tallControls` in the spec);
- logs an error in the browser's console;
- has a map that is hidden or doesn't load (the plain map in its place doesn't count);
- asks for anything from an outside service.

`touch-targets.spec.ts` opens the forecast's views at 390 px wide on a touch screen (MEDI-650). The snow type word, the stand-alone links and the "Compare a season" label must each answer 44 px both ways. A press anywhere on a weather alert's title must reach its button, not the link above it. A tap 20 px beside each marker on the Maps view's map must select it, on the base map and on the plain map. `/areas-table` must have no hidden "Show on map" button to focus.

`by-elevation.spec.ts` opens Charts for an area with two and with three elevations (MEDI-653), at both sizes: the elevations are side by side, nothing scrolls sideways, and the buttons are 44 px. It presses the switch and the table, makes another elevation the default and reloads, and checks the page when neither the save nor the other forecast works. Each test has a made-up session of its own, because the stand-in API keeps a session's default. It saves `by-elevation` and `by-elevation-dark` screenshots.

`maps.spec.ts` opens an area's [Maps view](area-maps.md) in light and dark at both sizes (MEDI-811), on made-up snow pictures. It counts the requests, checks that other views load no map code, follows an old `#nearby-map` link, keeps the choices over a reload, and scrolls the page past the map with one finger at 360 and 390 px. The made-up session `no-snow-data` has no NOAA data. It saves `maps` screenshots in `test-results/`.

`stake-overlay.spec.ts` opens Charts with a mouse at 1280 px and a finger at 390 px (MEDI-819). The [snow stake's](pin-chart-time.md) line, dots and cards must show and hide as the pointer, a pin, the keyboard, the slider and a day in the address say, and fade unless the reader prefers reduced motion. It also checks the season chart's marker. It saves `stake-shown` and `stake-hidden` screenshots, of the screen and not the whole page.

`chart-scroll.spec.ts` swipes the hourly charts [sideways](hourly-time-axis.md) on a touch screen at 360, 390 and 430 px (MEDI-916): to the last hour and back with every chart at the same hours, up and down, a tap after a swipe, 7 and 14 days, every hour with the arrow keys, the slider let go at the edge, the stake row that sticks, and a later day pressed on Overview. It saves `chart-scroll` screenshots.

`likely-range.spec.ts` opens Charts with a [likely range](probability-view.md) that fails (MEDI-654), in light and dark at both sizes. It presses Try again with the keyboard, reads the explainer, picks a model family and comes back: on the phone the explainer is closed then. Nothing may scroll sideways or be cut. It also opens Charts at the daily limit, where there is no button. It saves `likely-range` and `likely-range-error` screenshots.

`chart-models.spec.ts` switches a model off in Charts (MEDI-428), at both sizes: another device's page must come without that line before any script runs, and Back must show the last choice. It also saves with no connection, and as a made-up session whose saves fail: the page must say that the choice was not saved to the account. It saves `chart-models-not-saved` screenshots.

`connect.spec.ts` connects Claude (MEDI-831). It presses Allow with and without JavaScript, for `claude.ai` and for an app on this computer, and the browser must go there with the code and the state and no content security policy error. It also presses Cancel, opens a request the API refuses, goes through sign-in with a long request, and calls `/mcp` as Claude does. Chromium is told that `claude.ai` is a closed port on this machine, because Playwright can't answer a redirect itself. The stand-in's answers for it are in `claude-answers.mjs`.

`alerts-back.spec.ts` also changes an alert, opens a forecast and presses the browser's Back button: the Alerts page must show the saved change, and the next save must keep it.

`recent-avalanches.spec.ts` opens the Avalanche view, in light and dark at both sizes, and presses 30 days in [Recent reports nearby](avalanche-activity.md) (MEDI-693, MEDI-764): only that block changes, and nothing scrolls sideways. It opens a report with "Show more", and checks that a Canadian point's public reports show once. It also follows "See on the map" to the area's Maps tab. It saves `recent-avalanches` screenshots.

`history.spec.ts` opens the [History section](area-history-section.md) from the sub nav, in light and dark at both sizes (MEDI-701), and presses 30 days and Season. The address must keep the range over a reload, another view and Back. Nothing may scroll sideways, no date label may touch another or leave the panel, and the numbers show only where a day is wide enough. It saves `history` screenshots.

`avalanche-layer.spec.ts` opens the Areas map at a point's address with its [Avalanches layer](areas-map.md) on (MEDI-695), in light and dark at both sizes. It presses a dot, uses a filter, opens and closes the phone's sheet, presses a circle, and counts the requests: one for each view, none while the layer is off. It saves `avalanche-layer` screenshots.

`notifications.spec.ts` turns on notifications, hands the real service worker a push, checks that the browser's caches stay empty, and signs out. The sign-up with a push server, the permission and the drawing of the notification are stand-ins.

`offline-pages.spec.ts` opens Areas and a forecast's views as the installed app, switches the network off and opens the [kept copies](offline-pages.md): the banner, the danger, no danger once the avalanche forecast's time has passed, Medi's page for an address with no copy, and nothing left after sign-out, a session that ended or another account.

`install-note.spec.ts` opens Areas at 360 by 640 on a touch screen, in light and dark (MEDI-752): the [install note](install-as-app.md) is below the table and nothing scrolls sideways; Dismiss removes it, focuses the heading without going back to the top, and it stays away after a reload. It saves `install-note` screenshots.

`official-places.spec.ts` opens Areas as a user with no areas (MEDI-845), in light and dark at both sizes: the [official places](official-places-picker.md) from the API's own file, the filter, which must send no request, and the Save sheet from a row and from a pin. The sheet must say "Official Medi place" there, and "Custom place" for a spot pressed on the map. Nothing may scroll sideways and every control must be 44 px tall. It also follows "Somewhere else?" and back, opens the page when the list doesn't load, and uses the list with no WebGL. The made-up sessions `no-areas` and `no-areas-no-list` have no areas. It saves `first-area` screenshots.

`custom-areas.spec.ts` opens Areas and both areas' pages (MEDI-847), in light and dark at both sizes: the custom area has its "Custom" tag in the table and the heading, the one on an official place has none, and nothing scrolls sideways, also with a 60-letter name. On the map it presses an official place's open dot, on the base map and on the plain map, and its card must open with Open forecast and Save. It saves `custom-row`, `custom-heading`, `official-dots` and `official-card` screenshots.

`place-search.spec.ts` types in the header's [search box](place-search.md) and opens `/search` (MEDI-844), in light and dark at both sizes: "Medi places" and "Other map results" each label their own places, the arrow keys cross from one to the other with the highlighted place in sight, and Enter opens the official place's own point. For the made-up session `no-map-search` the map can't be searched, and the page must say so. It saves `place-search` screenshots.

`forecast-metric.spec.ts` opens a forecast's views at both sizes as an account on metric, in light and dark, and as one on inches (MEDI-898): no text may pass its box, and no chart label may sit over another, also with the widest amounts of a big storm. It then switches view and elevation, makes an elevation the default and reloads, and the page must stay in metric.

`units-switch.spec.ts` uses the footer's [Inches and Metric switch](length-units.md#product) at both sizes (MEDI-901): by keyboard on a forecast, which must change in place; in a second browser on the same account; before pressing Back; while an alert saves; and with no connection. For the made-up session `no-units-` the save fails, and the footer with its message must fit in light and dark with 44 px targets. Signed out there is no switch. It saves `units-switch` screenshots.

`daily-email.spec.ts` draws the [daily email](daily-digest.md#layout) the Go tests save, in inches and metric, with and without its style sheet (MEDI-767). Under 480 px each area must be a stacked block, and from there the table must have columns. Nothing may reach past the screen or be under 14 px. It opens no page of the web app. It saves `daily-email` screenshots in `test-results/`.

How a screen looks never fails it: no screenshot is compared with another. The screenshot is saved even when a check fails.

## Run it

```sh
pnpm --filter web exec playwright install chromium   # once
pnpm --filter web exec playwright test
```

It needs Node.js 24 (`.nvmrc`), and no Docker, account or `.env`. It builds the web app, then serves it on port 3100 with the stand-in API on 3101; both ports must be free. Add `-g areas` for some screens or `--project phone` for one size.

The screenshots go to `apps/web/e2e-screenshots/`, one flat folder, and beside each test's own files in `apps/web/test-results/`. Git ignores both.

## Add a screen

1. Add it to `SCREENS` in `apps/web/e2e/screens.spec.ts`: its name, address, `h1` and number of maps.
2. If its page calls an API route the stand-in doesn't have, the run prints `404 GET <route>` and the section shows as failed. Add the answer, in the API's shape, to each place's file in `apps/web/e2e/fixtures/`, under the route's path. The dates in it move to today by themselves, counted from the file's `recordedAt`.
3. Add the new call to `apps/web/e2e/answers.test.mjs`, which puts every answer through the web app's own API client.

The repo is public: fixtures hold no real account, email or secret.

## How it works

- `apps/web/playwright.config.ts` starts two servers: the stand-in API, and `next build` then `next start` with `MEDI_API_URL` pointing at it. `next start` warns that it doesn't work with `output: standalone`; it serves these pages all the same.
- **Session:** the web server only looks for the `medi_session` cookie and leaves the token to the API ([signed-in-api.md](signed-in-api.md)). The spec sets a made-up cookie and the stand-in accepts any token, so no Firebase emulator runs. It keeps the alert choices a test saves under that test's token, so a test that saves sets its own, new for each repeat and retry. Devices signed up for notifications and the units are kept the same way.
- **Stand-in API** (`stand-in-api.mjs`, with its answers in `answers.mjs` and `recorded-weather.mjs`): two places with a fixture file each. The weather, the avalanche zones and the weather office's discussion come from the recorded answers in `apps/api/internal/**/testdata`. The weather was recorded at Grand Mesa and serves for both places. The chances and the sky are made up from its hours, and the season's snowpack is the unit tests' made-up one. The numbers are for looking at, not for checking a forecast.
- **Outside services** (`outside-hosts.ts`): the browser's calls to the map's two tile hosts get a blank map style and flat terrain, and any other outside address is refused. The map still draws the zones and pins itself.
- Vitest runs the `*.test.*` files in `apps/web/e2e/`, and Playwright runs the `*.spec.ts` ones.
- **Streamed parts** (MEDI-931): while part of a page streams in, React holds it in a hidden element, so an id or class can match twice, and Playwright fails a check on one element that matches two. End such a locator with `:visible`, but not in a check that something is absent or hidden. Locators by role leave hidden copies out by themselves. `addHiddenCopy` (`hidden-copy.ts`) makes the second copy in a test.
