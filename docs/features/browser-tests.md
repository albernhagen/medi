# Browser tests

On every pull request, the `e2e` check opens Medi's main screens in Chromium and saves a picture of each (MEDI-523). A reviewer can see what a change looks like, and a screen that breaks in a real browser fails the check. They complement the unit tests, which never start a browser.

## Product

Each screen opens at a phone size (360 by 800) and a desktop size (1280 by 900), 12 pictures in all:

| Screen                     | Picture name                                                    | Theme          |
| -------------------------- | --------------------------------------------------------------- | -------------- |
| Sign-in, signed out        | `sign-in`                                                       | Light          |
| Areas                      | `areas`, `areas-dark`                                           | Light and dark |
| Red Mountain Pass forecast | `forecast-red-mountain-pass`, `forecast-red-mountain-pass-dark` | Light and dark |
| Rogers Pass forecast       | `forecast-rogers-pass`                                          | Light          |

The check fails when a screen:

- has no `h1` with the expected words (a forecast that didn't load has a different one),
- scrolls sideways,
- logs an error in the browser's console, or
- asks for anything outside the machine.

It never compares pictures, so a screen that only looks different passes.

**Where the pictures go:** `apps/web/e2e-screenshots/<screen>-<size>.png`, such as `areas-dark-phone.png`. A failing screen still gets its picture. Git ignores the folder. Playwright's own notes on a failed test go to `apps/web/test-results/`.

## Run it locally

```sh
pnpm --filter web exec playwright install chromium   # once, and after a Playwright update
pnpm --filter web e2e
```

It needs no Docker, Java or account. It builds the web app, serves it on port 3198 and stops it at the end; port 3199 must be free too.

## Add a screen

1. Add an entry to `SCREENS` in `apps/web/e2e/screens.spec.ts`: a picture name, the address and the `h1`.
2. When the page calls an API route that no test used before, add its answer to `apps/web/e2e/stand-in-api.ts` and a line for it to `stand-in-api.test.ts`. A missing answer prints `stand-in API has no answer: GET ...` in the run's output.

## Architecture

- **Config** (`apps/web/playwright.config.ts`): Chromium only, 4 workers, no traces, and 5 minutes at most for the whole run, build included. It serves the built app (`next build`, then `next start`), not the dev server. The platform's `e2e` workflow runs `playwright test` in each folder that has such a config.
- **Stand-in API** (`apps/web/e2e/stand-in-api.ts`): a small Node server that takes the Go API's place behind `MEDI_API_URL`. Playwright's global setup starts and stops it. Its answers are the web unit tests' samples (`sample.ts`, `nearby-sample.ts` and `season-sample.ts` in `apps/web/app/forecast`) and recorded provider answers in `apps/api/internal/*/testdata`. Each is moved to today when served, so the charts and chances line up.
- **What the numbers are:** the weather, US avalanche text and weather office discussion were recorded for Grand Mesa in February 2026 and are shown under Red Mountain Pass and Rogers Pass. Station readings, chances and Canadian text are made up. Never read a picture as a forecast.
- **Keeping the answers true** (`apps/web/e2e/stand-in-api.test.ts`): `pnpm test` reads every answer through the web app's own API client, on five dates that include a leap day and a clock change. When the client's idea of a route changes, this fails before any browser starts.
- **Signing in:** the web server only looks for the `medi_session` cookie, and the API decides whose it is ([sign-in](sign-in.md)). So a made-up cookie and the stand-in's `GET /me` are enough, with no Firebase emulator. The sign-in page gets placeholder Google settings, so it shows the button friends see. No test presses it.
- **No outside service:** the web server knows no address but the stand-in's. In the browser, the map's two tile hosts get a blank map style and a flat terrain tile from the test; any other outside request is blocked and fails the test. Chromium also runs with a rule that lets no host name resolve. The map shows the avalanche zones and pins, with no towns or roads.
- **Phone size:** only the window's size changes. Playwright's `isMobile` would widen the page's own measure of the window to fit a page that is too wide, and hide the sideways scroll.
- vitest skips `apps/web/e2e/*.spec.ts`, which only Playwright can run.
