# Summary input bundle

The AI summary will read one bundle per area: the weather models, the avalanche forecast, observations and the forecast discussion for today plus 2 days (MEDI-180, [ADR-0074](../architecture/adr/0074-summary-input-bundle.md)). Users see nothing yet; nothing calls the builder.

## What is in it

- **Weather** (Open-Meteo): for each of the 8 models and each day, the day's snowfall, highest gust and main wind direction (the mean of its hourly directions as unit vectors), and four 6-hour blocks (00:00, 06:00, 12:00, 18:00 local) of snowfall, highest gust and mean wind direction. A model day or block whose snowfall covers only some of its hours is marked `partial`, as its total is too low.
- **Avalanche** (avalanche.org, or Avalanche Canada for a Canadian point): danger by band with the day each rating is for (`date`, `validDay`), publish and expiry times, problems, the bottom line, discussion, summaries, notices and travel advice.
- **Discussion** (US): the NWS office's Area Forecast Discussion. The Go value also holds the office's place name, for the daily email; it is not in the JSON or the hash (MEDI-882).
- **Warnings** (US): the [NWS warnings and watches](us-weather-warnings.md) in force at the point, in the alerts section. An avalanche one is left out when the avalanche forecast's notices have it.
- **Town forecast and alerts** (Canada): Environment Canada's nearest town forecast and the alerts that hold the point.
- **History** (MEDI-688, [ADR-0308](../architecture/adr/0308-history-in-the-summary-input.md)): the 7 days before the one the current avalanche forecast is for. See below.
- **Observations** (Canada): up to 10 Avalanche Canada public reports from the last 7 days within 50 km. US zones have no source yet and are marked missing.
- **Mountain region** (MEDI-776, [ADR-0332](../architecture/adr/0332-mountain-region-in-the-summary-input.md)): the region the point is in, from the [mountain regions](mountain-regions.md) table: its name, corner of the state, other names and well-known places. The county comes from the cached [location lookup](location-lookup.md), asked about the rounded point for the place only, with no elevation. It is left out when the lookup fails or the county isn't in the table.

CAIC's Regional Discussion is never in it: the summary is shared, and that text is for a few named accounts only ([ADR-0144](../architecture/adr/0144-caic-regional-discussion-for-named-accounts.md)).

## History

The `history` section comes from what Medi stored and from the nearest snow station, through the service behind [`GET /history`](area-history.md). It calls no avalanche center and no weather model.

- `days`: 7 entries, oldest first. Each has the danger by band, the problems' names (at most 6), and the station's new snow, depth, low and high. `danger` is null when no stored forecast rates the day, `problems` when no forecast is stored or Medi stored it without reading its problems.
- `station`: the station's name. Its distance is left out, as two areas that share a summary would differ in it.
- `problemRuns`: for each current problem, `firstListed` (the first of these days that lists it, or the current forecast's day) and `daysInARow`, which counts the current forecast as day 1. A day with no stored forecast, or with `problems` null, ends the run and sets `mayBeLonger`. So does the start of the 7 days.
- `avalancheTrend` (danger and problems) and `stationTrend` (snow and temperature): `available`, or "no trend is available: fewer than 3 of the days have data". A day counts for the first when its forecast rates a band, for the second when the station has any of the four values. Without an avalanche trend, `problemRuns` is empty.
- With no current danger rating (the avalanche forecast failed, is missing, expired or off-season, or rates no band for its day), `avalancheTrend` says "no trend is available: there is no current danger rating, so past danger and problems are left out". Then `danger` and `problems` are null on all 7 days. The station's values and `stationTrend` stay.

The days end yesterday, or today when the center has already issued tomorrow's forecast, as Colorado does at 16:30. Today's station values are then those so far.

Only the API has this source. The daily email shows summaries the API made, and `cmd/summarize` has no Firestore, so its section is marked missing.

## Missing data

A source that fails or has nothing marks its section `missing` with a fixed reason, such as "the source failed" or "not covered by this source". A number with no value is `null`, never 0; a model that sent no gusts has a `null` gust.

## Limits

Every free text is plain text marked `untrusted`, cut at its limit and marked `truncated` when cut: 12,000 characters for the NWS discussion, 4,000 for forecast text, 1,500 for a problem, 2,000 for an alert, 1,000 for a town forecast period, 500 for a report. Lists are capped (6 problems, 6 alerts, 10 reports and so on). See `apps/api/internal/summary/bundle.go`.

## Share key and hash

`shareKey` is the same for every point that rounds to the same forecast point (0.01 degree, as the Open-Meteo cache rounds) and has the same time zone and avalanche zone. The avalanche zone and the history are looked up at the exact point; every other source is asked about the rounded point. So points with one key get the same content, but for the elevation, which the key leaves out ([ADR-0117](../architecture/adr/0117-avoid-list-in-code-and-fewer-summary-calls.md)), and the history's station, when another one is nearest. `hash` is the SHA-256 of the bundle without the key and hash, so the same inputs always give the same hash. Neither holds a user, an area name or a fetch time.
