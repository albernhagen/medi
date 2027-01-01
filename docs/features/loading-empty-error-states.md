# Loading, empty, error and not-covered states

MEDI-58 adds four shared screen states in `apps/web/components/states.tsx`. Screens that fetch live data use them, so every screen looks the same in each case.

## Product

- **Loading:** plain shapes where the forecast puts its name, summary, danger block and the four snow field charts, at the same heights, so the page doesn't jump when it loads. Screen readers hear "Loading the forecast"; the shapes are hidden from them. The pulse stops when the reader prefers reduced motion. When a [tab on the area page](area-views.md) is pressed, only that view's shapes show, under the header and the sub nav, and screen readers hear which view is loading (MEDI-922).
- **Empty:** a heading and one sentence that each page gives, such as "No forecast data" on the forecast page. The [areas dashboard](areas-dashboard.md) with no areas shows [places to pick from](official-places-picker.md) instead (MEDI-845). The old default, which said areas couldn't be saved yet, is gone (MEDI-97).
- **Error:** names the failed source, for example the NWS forecast discussion, and links to the original. It is announced to screen readers as an alert.
- **Not covered:** says which source doesn't cover the point and what it does cover, for example the NWS forecast discussion at a point in Canada. It is information: no heading, no alert role.
- All four sit flat on the ground colour, with no box. None uses red, which is kept for danger ratings.

- A page can give the empty state its own heading and sentence, and the error state its own reason in place of "Try again in a few minutes".
- **Too many requests** is a kind of error state for the API's per-user rate limit: the heading says "Too many requests" and the sentence says when to try again, never that the data didn't load ([rate limit](rate-limit.md), MEDI-487).

### Where they show

The live forecast page uses all four ([live forecast](live-forecast.md)): loading while the server waits for the API, empty when no model has data, error when the daily limit is reached or the API can't be reached (each with its own reason), and not covered outside the US and Canada. The `?state=` design preview is gone. The states use the theme tokens, so they follow the system setting and the theme switch.

## Architecture

The components are plain, with no data access. Text uses the existing `--ink`, `--quiet` and `--link` tokens, which meet 4.5:1 on the ground in both themes.
