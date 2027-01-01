# Area history

`GET /history` returns everything Medi stored about a point for each day of a date range (MEDI-683, part of the area history epic MEDI-673). The area page's [History section](area-history-section.md) shows its danger and problems.

One in, one out: this adds an endpoint and two data stores (each morning's avalanche zone outlines, and which days a point has an AI summary). They replace nothing: no route gives past days, and neither was kept anywhere.

## Product

The [History section](area-history-section.md) reads it, one request for each range. A Trend column on the Areas page will too. The AI summary reads its last 7 days from the same service, without the route ([summary input](summary-input-bundle.md#history)).

**Asked for** with `latitude`, `longitude`, `from` and `to` (local dates, `YYYY-MM-DD`, both included), at most 250 days. Like every route it needs a sign-in and counts toward the account's rate limit.

**Each day** has these parts. A part with nothing stored is null.

- `avalanche`: the last forecast issued for the day, for the zone the point was in that day. It has the zone, the center, the center's page, the danger by elevation band, the problems and the bottom line. Null means Medi has no forecast, never low danger. `problems` is null when Medi stored the forecast without reading its problems ([US backfill](avalanche-history-backfill.md)), and empty when the forecast lists none. A band off the danger scale has no level and its own rating, such as `earlySeason` or `noRating`. A forecast that runs for several days shows on its first day only.
- `weather`: what the weather models forecast that morning. Gust, wind, low and high temperature, lowest and highest freezing level, water and snow each have the mean, the lowest, the highest and the number of models. The wind direction has the mean and how far the furthest model is from it. AIGFS (a machine-learned US model) is left out, as in every mean on the site.
- `station`: the depth, new snow, snow water, low and high at the snow station near the point ([station history](station-history.md)).
- `hasSummary`: whether an AI summary was kept for the day. The text is not in the answer.

**Once per answer:** the time zone, and the station's name, elevation, distance, credit and the values its network doesn't publish. `stationStatus` is `ok`, `none` (no station within 25 miles) or `failed` (its network failed or took over 12 seconds; the rest of the answer still comes).

**`season`** is worked out from the days of the answer, so it covers the range asked for. A day with a value missing counts for nothing.

| Field               | Meaning                                                                                                                                                                                                           |
| ------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `dangerDays`        | How many days had each level, by the highest band                                                                                                                                                                 |
| `highDays`          | The dates at High or Extreme                                                                                                                                                                                      |
| `problems`          | Each avalanche problem's first day, and how many days in a row it has been listed up to the last forecast (0 when that one doesn't list it). A day without a stored forecast, or with `problems` null, ends a run |
| `snowfalls`         | The 3 largest 3-day falls at the station that share no day. All 3 days need a reading                                                                                                                             |
| `drySpell`          | The longest run of days with under 0.5 inches of new snow at the station. Depth sensors drift by less than that on a dry day                                                                                      |
| `lastAboveFreezing` | The last day the station's high was above 32 °F                                                                                                                                                                   |

**Errors:** 400 for a bad point or range, 401 without a sign-in, 429 over the rate limit, 503 `history_unavailable` when Firestore can't be read and 503 `daily_limit` when the day's reads for everyone are used up.

**Not in it:** Colorado's Regional Discussion, reported avalanches and past seasons as a comparison.

**When history starts:** the avalanche part on the first morning the zone outlines are stored, the weather part when an area at that point (rounded to 0.01 degrees) was first saved, the station part as far back as its network goes, and `hasSummary` on the day this shipped. Forecasts filled in for earlier days ([Canada](canadian-avalanche-backfill.md), [US](avalanche-history-backfill.md)) are not shown, because those days have no zone outlines. Today's avalanche part shows after the morning's digest run.

## Architecture

- `apps/api/internal/history` (domain) owns the ports `Avalanche`, `Weather`, `Summaries`, `Stations` and `Timezones`, the joining (`history.go`), the values across models (`weather.go`) and the season figures (`season.go`). It has no port that could call an avalanche center or Open-Meteo.
- The adapters are the ones that write the data: `avalanchehistory/firestorehistory` (`Tiles`, `ZoneDays`), `forecastcheck/firestorerecords` (`DaysZero`) and `summary/firestoresummaries` (`DatedDays`). `snowpack.HistoryService` is the station.
- **The zone of a day** comes from that day's stored outlines, looked up as the live forecast does ([avalanche history](avalanche-history.md#the-days-zone-map)).
- **The summary of a day** is found by the point, in `summaryPoints`, so it needs no zone and is the same for every range.
- **Reads:** a season is 40 Firestore queries in the US and 53 in Canada, 8 at a time, for a point that stays in one zone. It is 277 and 290 when the zone gets a new ID every day. A day costs at most 5 document reads, more only when a center issued twice. At most 50,000 days are read a UTC day in each API process, the AI summary's 7 for each request included.
- `apps/api/cmd/api/history.go` only parses the request and shapes the answer.
- Tests: `internal/history/*_test.go` for the rules. `cmd/api/history_test.go` runs the morning's step on Avalanche Canada's recorded answers, then the route on what it stored, and fails if any host but Firestore is called.
- Decision: [ADR-0290](../architecture/adr/0290-area-history-route.md). Security: [area history](../security/area-history.md).
