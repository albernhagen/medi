# App shell

Every page renders inside the app shell (MEDI-57): a top bar with Medi's name, the search box and "Use my location" on signed-in pages ([place search](place-search.md#search-box-in-the-header-medi-310), MEDI-310), the navigation (signed-in pages too, MEDI-413) and the area header, and, for signed-in readers, a footer with the light/dark theme switch (moved from the top bar by MEDI-290; hidden when signed out by MEDI-483). The root layout (`apps/web/app/layout.tsx`) adds it, so new pages get it without doing anything. The code is in `apps/web/app/shell/`, the theme rules in `apps/web/lib/theme.ts`.

## Product

- **Area header:** the live point's name (a saved area's own name, the same as the page heading: [forecast heading](forecast-heading.md)) and when its data was fetched, in the point's time zone, such as "Mesa Lakes, Forecast as of Thu, Feb 19, 1:00 PM MST". It shows only on `/forecast` with a forecast; other pages show the "Medi" name alone. It never names the old sample area. With no fetch time it shows the name alone.
- **Navigation:** Forecast opens `/forecast` and Areas opens the [areas dashboard](areas-dashboard.md) at `/areas` (MEDI-97). The items are page links only and the same on every page. Jumps within a forecast (Avalanche, Discussion and the other sections) moved to the forecast's "On this page" row (MEDI-431; see [live-discussion.md](live-discussion.md) and [avalanche-forecast-page.md](avalanche-forecast-page.md)); the list is `forecast/page-sections.ts`. The item for the page in view is marked: Forecast on `/forecast`, Areas on `/areas`.
- **Medi's name** opens the [areas dashboard](areas-dashboard.md) and shows at every width (MEDI-310).
- **Desktop (above 700 px):** a 64 px top bar on the ground colour. The current item has a 2 px ink underline. The area header has a line of its own under the bar's first line; at 1000 px and narrower the search box does too, above it.
- **Phone (700 px and narrower):** the top bar's first line is Medi's name and "Use my location", then the search box at full width, then the area header, and leaves out the words "Forecast as of" so the time fits on one line (screen readers still hear them). The navigation is a bar fixed to the bottom of the screen on the raised colour, with a 1 px rule on top, each item an icon above its label. The page has room at the bottom so the bar never covers its end. Nothing scrolls sideways at 360 px.
- **Footer:** under every signed-in page (signed out, there is no switch and no footer bar), on the footer colour, so on `/forecast` it reads as the end of the forecast's own footer. It holds the Light and Dark switch, its buttons at least 44 px tall.
- **Theme:** signed-out pages hide the switch but still follow the saved choice, else the system setting (the head script does not depend on the switch). The app follows the system light or dark setting. Pressing Light or Dark overrides it and is kept in the browser, so it lasts across reloads. The pressed button shows the theme in use. There is no way back to "follow the system" other than clearing the site's storage; design.md lists only the two choices.
- A "Skip to content" link appears on the first Tab press.

To check it, run `pnpm --filter web dev`, open `http://localhost:3000/forecast` at 360 px and 1280 px wide, and try both themes.

## Architecture

- `layout.tsx` renders `AppShell` around every page and puts a short script in `<head>`. The script reads the stored choice (`medi-theme` in localStorage) and sets `data-theme` on `<html>` before the page paints, so a stored choice never flashes the other theme. `<html>` has `suppressHydrationWarning` because the script changes that attribute before React loads.
- `globals.css` applies the dark tokens under `prefers-color-scheme: dark` unless `data-theme="light"`, and under `data-theme="dark"` always ([design tokens](design-tokens.md)).
- The area header comes from the root layout's `@area` slot: `app/@area/forecast/page.tsx` reads the point from the query string and shares the page's API answer ([ADR-0051](../architecture/adr/0051-live-forecast-point-in-the-address.md)). `AppShell` shows whatever the slot renders, and nothing on other pages.
- The bar is a CSS grid with named areas (brand, search, locate, nav, note, area) per width, so each part keeps its place and a line with nothing in it takes no room.
- `ThemeSwitch`, `Nav` and `AreaHeader` are client components: the switch reads and writes localStorage, and the navigation reads the current path. `AreaHeader` reads the path too, to show only on `/forecast`, even if the slot keeps old content after an in-app navigation. `AppShell` renders on the server.
- Storage can be blocked (private mode, blocked site data). Then the switch still changes the theme for the open page, and the system setting applies after a reload.
- The choice is a two-word value stored only in this browser. Nothing is sent to the server, and the head script only accepts "light" or "dark".
- Tests: `lib/theme.test.ts` (resolving the theme, and the head script on a reload), `app/shell/shell.test.tsx` (area header, navigation, current item, section anchors, phone layout rules, the switch in the footer and pressing it), `app/tokens.test.ts` (the two dark blocks match).
