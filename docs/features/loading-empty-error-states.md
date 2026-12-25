# Loading, empty, error and not-covered states

MEDI-58 adds four shared screen states in `apps/web/components/states.tsx`. Later screens that fetch live data use them, so every screen looks the same in each case. Nothing fetches data yet.

## Product

- **Loading:** grey skeleton shapes where the forecast puts its header, cards and charts. Screen readers hear "Loading the forecast"; the shapes are hidden from them. The pulse stops when the reader prefers reduced motion.
- **Empty:** "No saved areas yet", with a plain explanation of how to add an area (enter a latitude and longitude on the home page, then save it). The add-area flow itself is not built.
- **Error:** names the failed source, for example the NWS discussion, and links to the original. It is announced to screen readers as an alert.
- **Not covered:** one sentence saying a source does not cover this point, for example the NWS discussion at a point in Canada. It is information: no alert role and no error wording. Errors and not-covered notes use theme tokens only, so neither is red.

### Preview

Open `/forecast?state=loading`, `?state=empty`, `?state=error` or `?state=not-covered` to see each state in place of the mock forecast. Any other value shows the normal page. The states use the theme tokens, so they follow the system setting and the theme switch.

## Architecture

The components are plain, with no data access. `app/forecast/state-preview.tsx` is a client component that reads the query with `useSearchParams` inside a `Suspense` boundary. The page stays static: its static HTML is the full forecast, and the client swaps in a state when the parameter is set. Contrast uses the existing `--ink`, `--quiet`, `--rule` and `--raised` tokens, which already meet 4.5:1 in both themes.
