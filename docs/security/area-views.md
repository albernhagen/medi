# Security: area views

Covers the `view` and `day` address parameters of the area page, the sub nav's links and the move from an old section link to its view (MEDI-706, [feature](../features/area-views.md)). The point, `area`, `elevation` and `name` parameters are in [live-forecast.md](live-forecast.md), [forecast-elevations.md](forecast-elevations.md) and [link-place-name.md](link-place-name.md).

## Entry points

| Entry point              | Who can reach it                                               | Authentication     | What it can do                                                       |
| ------------------------ | -------------------------------------------------------------- | ------------------ | -------------------------------------------------------------------- |
| `GET /forecast?…&view=`  | Anyone can write the link; only a signed-in user sees the page | The session cookie | Picks one of five fixed views; anything else is Overview             |
| `GET /forecast?…&day=`   | The same                                                       | The same           | Marks a day the forecast has; anything else is ignored               |
| `#section` in an address | The same                                                       | The same           | Moves the page to a fixed view, only for an id in `page-sections.ts` |

## Controls

- `view` and `day` are compared with fixed lists and never sent to the API, shown as text or used as a path.
- Links between views always start with `/forecast?` and hold the rest of the query encoded by `URLSearchParams`, so an address can't make them lead off the site or run script.
- The browser's move keeps to `/forecast` too, and happens only to a view the point has, so a link can't make the page loop.
- A view makes fewer API calls than the old page did, and the sub nav loads nothing ahead of a press. The [per-user rate limit](rate-limit.md) still bounds the calls.

## Open risks

None new.
