# What Claude can see in Medi

Everything a page of Medi shows should be there for Claude too, for a person who [connected it](mcp-connection.md). This page lists every tool Claude has and who gets it, and says how a check keeps the list complete (MEDI-837). Medi gains pages often, and a new one whose data Claude can't get now fails a test.

One in, one out: nothing goes. The one tool this added, `get_estimated_snow`, replaces none: the others give readings at stations, or the depth weather models forecast.

## Product

### Every tool

| Tool                      | Who gets it  | What it gives                                                                                                                       |
| ------------------------- | ------------ | ----------------------------------------------------------------------------------------------------------------------------------- |
| `whoami`                  | everyone     | The connected account ([connection](mcp-connection.md))                                                                             |
| `find_place`              | everyone     | Places by name, what is at a point, or the well-known places in a state or round a point ([weather tools](claude-weather-tools.md)) |
| `get_forecast`            | everyone     | The forecast for up to 10 places and 14 days ([weather tools](claude-weather-tools.md))                                             |
| `get_snow_chances`        | everyone     | The odds of snow amounts and strong gusts ([weather tools](claude-weather-tools.md))                                                |
| `get_weather_warnings`    | everyone     | Warnings in force at a place ([weather tools](claude-weather-tools.md))                                                             |
| `get_forecast_discussion` | everyone     | What the local forecasters wrote ([weather tools](claude-weather-tools.md))                                                         |
| `get_snowpack`            | everyone     | Percent of normal and depth at the nearest station, up to 10 places ([snowpack tools](claude-snowpack-tools.md))                    |
| `get_snow_season`         | everyone     | One place's season against normal and past years ([snowpack tools](claude-snowpack-tools.md))                                       |
| `list_snow_stations`      | everyone     | The stations round a place with their readings ([snowpack tools](claude-snowpack-tools.md))                                         |
| `get_estimated_snow`      | everyone     | NOAA's estimate of depth and water at up to 10 places, station or not ([snowpack tools](claude-snowpack-tools.md))                  |
| `get_avalanche_forecast`  | everyone     | The center's forecast for up to 10 places ([avalanche tools](claude-avalanche-tools.md))                                            |
| `list_avalanche_danger`   | everyone     | Every zone's rating in a region ([avalanche tools](claude-avalanche-tools.md))                                                      |
| `list_nearby_avalanches`  | everyone     | What slid near a place in the last 30 days ([avalanche tools](claude-avalanche-tools.md))                                           |
| `get_regional_discussion` | everyone     | CAIC's Regional Discussion ([avalanche tools](claude-avalanche-tools.md))                                                           |
| `list_areas`              | everyone     | The person's own saved areas ([area tools](claude-area-tools.md))                                                                   |
| `compare_areas`           | everyone     | The Areas table for those areas ([area tools](claude-area-tools.md))                                                                |
| `save_area`               | everyone     | Adds an area. The only tool that changes anything ([area tools](claude-area-tools.md))                                              |
| `get_area_summary`        | everyone     | The stored AI summary and Chris Tomer's part ([area tools](claude-area-tools.md))                                                   |
| `get_area_history`        | everyone     | What Medi stored for past days ([area tools](claude-area-tools.md))                                                                 |
| `get_forecast_scores`     | everyone     | How close each model has been ([area tools](claude-area-tools.md))                                                                  |
| `get_admin_status`        | Medi's owner | The Admin page's jobs and caps. Nobody else's Claude knows that it exists ([area tools](claude-area-tools.md))                      |

### What each account sees

- **Everyone invited** gets the same 20 tools. The area tools only ever see that person's own saved areas.
- **CAIC's readers**, at most 3 accounts, also get two things from tools everyone has: the text of CAIC's (the Colorado Avalanche Information Center's) Regional Discussion, and the avalanches and field reports sent to CAIC. Anyone else gets a link, or a note that some records are limited ([who reads it](caic-regional-discussion.md#who-reads-it)).
- **Medi's owner** has one tool more, `get_admin_status`.
- **Nobody's Claude** gets the invite list, anyone else's email or areas, or the devices that get notifications.

### What is still missing

The avalanches in a whole region or from past seasons, which the Areas map shows, need a tool of their own. Until then `list_nearby_avalanches` has the last 30 days within 31 miles of a place.

## Architecture

- **The table.** `apps/api/cmd/api/testdata/mcp-coverage.json` has an entry for every signed-in route, and for every host a page's code names: the map's pictures, and the links to sources. An entry is the `tools` that give Claude the data, or a short `reason` why none does.
- **The routes.** `cmd/api/mcpcoverage_test.go` lists the router's own routes. It fails, and names the route, when one has no entry. It also fails when an entry names a tool that doesn't exist or a route that is gone.
- **The pages.** `apps/web/lib/mcp-coverage.test.ts` reads the web app's code for addresses and fails for a host without an entry. An address an API answer holds isn't in the code; its route's entry covers it. A host put together from variables isn't found.
- **The list's length.** Claude reads every tool's name, description and input in each chat with Medi. The Go test keeps those under 24,000 bytes, about 8,000 tokens. The schemas of the answers are not in that count.
- **This page.** The same test compares the table above with what each account is given.

**To add a signed-in route:** add its entry to the table. If its data should reach Claude, [add a tool](mcp-connection.md#architecture) and a row above. Each description says when to use the tool and, where two are close, which one to ask for what.
