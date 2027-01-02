# Claude's weather tools

Claude can answer "freezing levels at Rogers Pass for 14 days" or "which of these eight passes gets the most snow this week" from Medi's own forecast (MEDI-832). The five tools are on Medi's [MCP endpoint](mcp-connection.md), the address Claude connects to. They give the numbers the site shows. Security: [claude-weather-tools.md](../security/claude-weather-tools.md). Decision: [ADR-0365](../architecture/adr/0365-claude-has-one-share-of-the-open-meteo-cap.md).

One in, one out: nothing goes. The tools answer from services the site has, and Claude had no weather before. The one new store, `mcpOpenMeteoCalls`, holds a daily count that nothing else keeps.

## Product

A missing value is always `null`, never 0. The unit is in each field's name, except in the two parts that have the site's own shape (`conditions` and `byModel`), where `units` gives it. Every forecast says when Medi got it from Open-Meteo (`fetchedAt`) and credits Open-Meteo.

### `find_place`

Takes a `name`, a `latitude` and `longitude`, or a `state`.

- **A name** gives the [search box's places](place-search.md), at most 8, with their kind and region: those on Medi's own list first, marked `official`. When the map can't be searched, `unavailable` says so and the official places still come back.
- **A point** gives its elevation, county and time zone, the peaks, passes and ski areas within 10 miles, and the [official places](official-places.md) within a mile. `radiusMiles`, up to 100, looks further for official places. It never gives a place a person saved. A part that failed is named in `unavailable`.
- **A state or province**, in full or as two letters, gives every official place there, such as all 35 in Utah. Any other state is refused with the nine the list covers.

### `get_forecast`

Takes `places`, 1 to 10 of `{name, latitude, longitude, elevationFeet}`. `elevationFeet` is another elevation of the same place, with the site's limits ([area elevations](area-elevations.md)). `startDate` and `days` pick the days: today and 14 when left out.

Each place has one value a day for snow, water, rain, high, low, daytime wind, gusts and freezing level. Each value has the `average`, `low` and `high` of the models and the models behind it. To keep the answer short, `models` holds a position in `modelSets`, the lists of model names.

- **Which models count:** the ones on the site's [day cards](day-strip.md). A model whose day is partial is left out, and AIGFS always is.
- **`middle`** is the median. The day cards show it for the high, the low and the gusts, so those three have it. For snow the cards show the average.
- **Freezing level** is each model's highest from 6 AM to 6 PM, as on the Areas page. Only GFS, ICON and RRFS send one. ICON stops after about 7 days and RRFS after about 3.
- **Wind** is each model's average from 6 AM to 6 PM, also as on the Areas page.
- **Sky** is the day card's word. It comes from Open-Meteo's one best value for the place, because a word has no average.
- **Terrain-adjusted** snow and water are there when a [station fit](terrain-adjusted-total.md) is stored for the place. `terrainAdjustment` says which station, or why there are none.
- **`total`** adds up the days' averages, so places are easy to compare.

`detail: hourly` and `detail: models` are for one place and at most 3 days. `hourly` has the models together, hour by hour, as the [hourly charts](hourly-charts.md) draw them. The snow total runs from the forecast's first hour, as on the chart. `models` has each model's own hours and days, from `GET /weather/forecast`.

### `get_snow_chances`

Takes 1 to 3 places, with `elevationFeet`, `startDate` and `days` as above. It gives the chance of at least 1, 6 and 12 inches of snow a day, the 10th, 50th and 90th percentile of the day's snow, and the chance of gusts of 30 and 50 mph, for all ensembles together and for each. `detail: hourly` adds up to 3 days of hours from all ensembles together: the running snow total, gusts and temperature. The numbers are `GET /weather/probabilities`'s ([weather probabilities](weather-probabilities.md)).

The description tells Claude that this is costly, and to ask only when the person wants chances.

### `get_weather_warnings` and `get_forecast_discussion`

Both take one place. In the US they give the National Weather Service's warnings and discussion. In Canada the warnings are Environment Canada's alerts, and the discussion tool gives the nearest town's forecast, both with its licence. The warnings tool asks for the alerts alone. When warnings can't be read the tool answers with an error, never an empty list.

### When a place fails

Each place has a `status`: `ok`, `not_covered` or `failed`, with the `reason` in words. The others still come back. The reasons are a point outside the US and Canada, an elevation out of range, a source that failed, one that took over 45 seconds, and the daily limit.

### The daily limit

Every tool that can call Open-Meteo spends from one share, a quarter of the API's daily cap ([call budget](open-meteo-call-budget.md)). Past it, a place with a forecast from the last 12 hours still gets that one. Any other place gets the reason, with the time calls start again. Claude's share running out doesn't affect the site's pages. Claude's snow chances also count in the ensembles' half of the cap, which the page's chances share, so they stop when that half is used up.

### Long answers

An answer is at most 60,000 characters of JSON. Ten places with everything there is are about 40,000, and 3 days of every model about 32,000. If ten places ever passed the limit, the last ones would be marked `failed` with a note to ask again. Long texts are cut, and `leftOut` says so.

## Architecture

- `apps/api/cmd/api/mcptools_weather.go` has `get_forecast`, `get_snow_chances` and `claudeWeather`, the services that spend from Claude's share. `mcptools_places.go` has `find_place`, and `mcptools_weather_words.go` the last two.
- `internal/weather/daily_consensus.go` has the page's rules across models: the day cards, the adjusted total and the charts. `internal/weather/mcp.go` has the share.
- `CachingClient.SpendingFrom` (`internal/providers/openmeteo/cache.go`) is the page's forecast cache with another budget. `NewLocationServicesWithShare` (`internal/location`) does the same for the fallback elevation.
- The chances, the per-model hours, the warnings and the discussions go through the same mapping functions as the site's routes.
- Tests: `cmd/api/mcptools_weather_test.go` calls the tools through `/mcp` and compares them with the site's routes, over one cache and one budget. `mcptools_places_test.go` has the other three tools. The rules are in `daily_consensus_test.go`; `testdata/day_card_sky.json` is also read by the web's `day-strip.test.ts`.
