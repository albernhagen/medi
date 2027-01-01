# Claude's area tools

Claude can compare a person's saved areas, read what Medi stored about each, and save a new one (MEDI-835). The tools are on Medi's [MCP endpoint](mcp-connection.md), the address Claude connects to. Each person gets only their own areas. Security: [claude-area-tools.md](../security/claude-area-tools.md). Decision: [ADR-0376](../architecture/adr/0376-claude-can-add-an-area-and-owner-tools-have-their-own-server.md).

One in, one out: nothing goes. The tools answer from services and stores the site has, and Claude couldn't see saved areas before.

## Product

Six tools only read. `save_area` is the one tool on the endpoint that changes anything, and its MCP annotations say that it adds and never destroys. A missing value is `null` or left out, never 0. An area that belongs to someone else gets the same answer as one that doesn't exist: "area not found".

### `list_areas`

The person's [saved areas](saved-areas.md), oldest first, with the elevations they follow, which one is the default, and every [alert choice](alert-choices.md). The other tools take the `id`.

### `compare_areas`

The [Areas table](areas-dashboard.md) for every area, or for the `areaIds` given: snow over 24 hours, 3 days, 7 days and 14 days, three days of temperature, sky, wind and freezing level, the avalanche danger, measured new snow and snowpack.

- **The numbers are the table's**, rounded as the table rounds them: whole inches from 1 inch up, tenths below, whole degrees and mph, and freezing levels to 100 ft.
- **14 days** (`snowNext14Days`) has `models`, how many models it rests on, and is left out with fewer than 2. It uses fewer models than 7 days, so it can be the lower of the two.
- **Snow at the other elevations** the person follows is in `otherElevations`.
- **Good snow** is there under the table's rule: never with High danger or an avalanche warning.
- **One part failing** never hides the others. `weatherReason` says why there is no weather. An area that isn't in after 50 seconds has `failed` with the reason.

### `save_area`

Saves a place under the person's own name for it, with up to 2 other elevations. Medi's rules for saving hold: 25 areas, each official place once, the name's and the elevations' limits, the US and Canada only. A refusal has the site's own words.

- **By name alone**, it looks the name up on the map only, not on Medi's official list as the search box does. If the map search fails, it saves nothing. It saves only when one place has exactly that name. When several do, or none does, it saves nothing and lists what it found with their points, so Claude can ask.
- **By point**, with `latitude` and `longitude` from `find_place`, it saves that point.
- **On an official place** when one of that name is within a mile, or any is closer than 0.1 mile. Any other point is the person's own place. The site asks instead when an official place is near ([adding a place](add-a-place.md)).
- **A point the person has already is refused**, also for a place of their own. The site allows that one, but Claude can send a call twice.
- **It can't rename or delete** an area or change its alerts. A new area starts with the site's default alerts, such as the daily email.

### `get_area_summary`

Medi's [AI summary](ai-summary.md) and [Chris Tomer's part](tomer-video-summary.md) for one area, as stored. His part may be from a video of some days ago: it has the video's date, and the newest video when that is another. Each has a `status`: `stored`, `none` or `failed`, and a note in words for the last two.

It never asks Claude or Gemini for a new one. The stored summary is checked again against the avalanche forecast of now, as on the site, so a slope the center no longer rates Low or Moderate isn't suggested. One made from a replaced or expired forecast, or 24 hours old, counts as none. The site may make a new one where this tool says `none`.

### `get_area_history`

The [stored days](area-history.md) at an area or a point, from `from` to `to`: the avalanche forecast issued for the day, what the models forecast that morning, and what the station measured. One call gives at most 31 days, the first ones of the range. `more` then says which `from` and `to` to ask for next.

### `get_forecast_scores`

How close each model's water forecasts came over the last 60 days: at one area ([forecast scores](forecast-scores.md)), or at the [benchmark sites](benchmark-scores.md) without one.

### `get_admin_status`

For Medi's owner only: the [Admin page's](admin-status.md) jobs and caps. It isn't in anyone else's list of tools, and a call from them is refused. It has no invite list, email or last-used day, and no other tool has anyone else's either.

### The daily limit

New Open-Meteo calls spend from Claude's share of the daily cap ([call budget](open-meteo-call-budget.md)), never from the Areas page's or the scores'. An area whose forecast isn't saved costs 9 weighted calls, so 25 areas cost at most 225 of the share's 2,000.

### Long answers

An answer is at most 60,000 characters of JSON. 25 areas with three elevations each are about that long. Past it, `compare_areas` first leaves out the 14 days at the other elevations, then the last areas, and `leftOut` says so and names them. A month of history has its texts cut first. If that isn't enough, its last days go and `more` starts from there.

## Architecture

- `apps/api/cmd/api/mcptools_areas.go` has `list_areas`, `compare_areas` and `save_area`; `mcptools_areas_read.go` has the summary, history and scores; `mcptools_admin.go` the owner's.
- `App.claudeAreas` holds what the tools use in place of the site's services. It has the summary stores and no service that can write a summary, so no Claude or Gemini request can start here.
- `areaGlance` (`areaglance.go`) makes the glance for the page and for Claude. `newCompareToolArea` rounds it with the rules of `apps/web/lib/units.ts` and `compare.ts`: change them together.
- `weather.NewTodayServicesWithShare` gives Claude the glance's own answers with another budget. `forecastscore.Service.WithForecasts` reuses the site's scores and keeps Claude's refusals to itself.
- `officialplaces.List.ForArea` picks the official place, as `placeToSave` does on the web. `areas.NewArea.OnePerPoint` refuses a point the person has.
- `addOwnerMCPTools` registers a tool for the owner. `newMCPHandler` picks the server for each call by the account.
- Tests: `cmd/api/mcptools_areas_test.go` calls the tools through `/mcp` and compares them with the site's routes over one store and one cache.
