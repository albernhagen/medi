# Loading, empty, error and not-covered states

MEDI-58 adds four shared screen states in `apps/web/components/states.tsx`. Later screens that fetch live data use them, so every screen looks the same in each case. Nothing fetches data yet.

## Product

- **Loading:** plain shapes where the forecast puts its name, summary, danger block and the four snow field charts, at the same heights, so the page doesn't jump when it loads. Screen readers hear "Loading the forecast"; the shapes are hidden from them. The pulse stops when the reader prefers reduced motion.
- **Empty:** "No areas yet", and how to look a place up on the home page. It says that areas can't be saved yet; change that sentence when saving ships (M5).
- **Error:** names the failed source, for example the NWS forecast discussion, and links to the original. It is announced to screen readers as an alert.
- **Not covered:** says which source doesn't cover the point and what it does cover, for example the NWS forecast discussion at a point in Canada. It is information: no heading, no alert role.
- All four sit flat on the ground colour, with no box. None uses red, which is kept for danger ratings.

### Preview

Open `/forecast?state=loading`, `?state=empty`, `?state=error` or `?state=not-covered` to see each state in place of the mock forecast. A line at the top says it is a preview. Any other value shows the normal page. The preview goes away when the live forecast page uses these states itself. The states use the theme tokens, so they follow the system setting and the theme switch.

## Architecture

The components are plain, with no data access. `app/forecast/state-preview.tsx` is a client component that reads the query from the address. The page stays static: its HTML is always the full forecast, and the browser swaps in a state when the parameter is set. Text uses the existing `--ink`, `--quiet` and `--link` tokens, which meet 4.5:1 on the ground in both themes.
