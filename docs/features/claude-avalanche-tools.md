# Claude's avalanche tools

Claude can answer "what is the danger near Red Mountain Pass, and what has slid nearby" from what Medi already collects (MEDI-834, [ADR-0345](../architecture/adr/0345-avalanche-tools-for-claude.md)). The four tools are on Medi's [MCP endpoint](mcp-connection.md), the address Claude connects to. They use the same services as the site's avalanche routes. Security: [claude-avalanche-tools.md](../security/claude-avalanche-tools.md).

One in, one out: nothing goes. The tools answer from services the site already has, and Claude had no avalanche data before.

## Product

- **The center's own words.** Texts are the avalanche center's, without HTML. Each tool's description tells Claude to name the center, give its link, and never present Medi's data as a safety decision.
- **Expired comes first.** When a forecast, a zone's rating or a discussion has expired, the answer starts with `expiredNotice`, a sentence that says so.
- **Nothing found isn't safe.** A place without a forecast gets a reason in words that says so.
- **Long answers** are at most 60,000 characters of JSON. `leftOut` says in words what is missing. Every text is cut to the same size first, and a cut text ends with `[…]`.

### `get_avalanche_forecast`

Takes `places`, 1 to 10 of `{name, latitude, longitude}`, and answers with one entry a place in the same order. A place that failed, or isn't in after 25 seconds, is marked `failed` and doesn't hold back the others.

- **`status`** is `ok`, `no_zone`, `off_season`, `no_forecast` or `failed`.
- **The forecast** has the zone, the center, its link (`forecastUrl`), issue and expiry times, danger by elevation band for today and tomorrow, problems, the bottom line, and the warnings in effect. It is the answer of [`GET /avalanche/forecast`](avalanche-forecast.md) in a shorter form. Avalanche Canada's third day is left out.
- **In the evening** (MEDI-885), when the center's forecast starts tomorrow, `danger` has only the days to come. Today's is in `endedToday`, with when its forecast ended, and a note says so; with none saved the note says that. `compare_areas` has the same in `today` and `todayNote`. The rule is the [Areas page's](area-glance.md).
- **Expired:** there is no danger rating. The old problems and text are still there, as in the route.
- **`fullText`**, for one place only, adds the discussion, each problem's text, the other summaries, the travel advice and the forecaster's confidence.

### `list_avalanche_danger`

Takes `region`, `box` or both, and lists each zone with its single rating for today, its center, its link and when the rating expires. There are no outlines.

- **`region`** is a US state (full name or two letters), a center's short id such as `CAIC`, or part of a center's or zone's name. A state's full name gives that state's zones only, not a center with the word in its name.
- **`box`** has `south`, `west`, `north` and `east`. A zone counts when some of it is in the box.
- **`latitude` and `longitude`** are roughly the middle of the zone. CAIC gives all its zones the name "CAIC zone", so nothing else tells them apart.
- **`rating`** is `expired` when the last rating is too old, and `noRating` off-season or when the center gave none.
- A zone whose rating is for a later day, from a forecast published that afternoon, has that day in `ratingDate` (MEDI-885). The list doesn't look up today's rating: `get_avalanche_forecast` has it.
- When no zone matches, the answer is an error, because an empty list could read as no danger. It lists the centers' names, or, when a source of zones has failed, names that source and says to ask again.

### `list_nearby_avalanches`

Takes one place, and optionally `maxMiles` (up to 31, the 50 km of the site), `from` and `to`. It lists avalanches and field reports, newest first, each with its date, distance, source and link.

- **Days** are UTC dates in the last 30 days. Without dates it is the last 7.
- **Limits** on days and miles apply to each record. An avalanche within them is listed by itself when its field report is outside them.
- **Sources** are those of [`GET /avalanche/activity`](avalanche-activity.md): Avalanche Canada's public reports and, for some accounts, the avalanches and field reports sent to CAIC, Colorado's avalanche center. Field reports come with the signs of instability, the weak layers and whether the place is only approximate. Medi has none for other places, and the description says so.
- **`limited`** says that some records are limited, for a place in or near Colorado, when the account isn't one of [CAIC's readers](caic-regional-discussion.md#who-reads-it). It never says whether there are any.
- At most 200 reports are listed, as on the route: the oldest without an avalanche are left out first. An answer over the size limit is shortened in the same order. `total` counts all that were found. The reporter's name is never there, as on the site.

### `get_regional_discussion`

Takes one place in Colorado. One of CAIC's readers gets CAIC's [Regional Discussion](caic-regional-discussion.md) with its title, issue time and expiry time. Anyone else gets `link_only` and CAIC's link, and Medi asks CAIC nothing. The other statuses, `not_caic`, `paused`, `none` and `failed`, have the link and a reason.

An expired discussion comes with its text, after the notice. The site shows only its date.

## Architecture

- `apps/api/cmd/api/mcptools_avalanche.go` adds the tools, reads their input, turns HTML into plain text and shortens long answers. It reuses the routes' mappings, so Claude and the site get the same values.
- `isCAICReader` and `regionalDiscussionFor` in `cmd/api/avalanchediscussion.go` serve both the routes and the tools. The account check is in no other place.
- `internal/avalanche/zonebox.go` has the rule for a zone in a box, and a zone's middle. `ZoneOutline` in `zones.go` now has its US state and whether its rating has expired.
- `GET /avalanche/reports` has no tool of its own: its reports are in the same store that `list_nearby_avalanches` reads.
- Tests: `cmd/api/mcptools_avalanche_test.go` calls the tools through `/mcp`, and `zonebox_test.go` tests the box.
