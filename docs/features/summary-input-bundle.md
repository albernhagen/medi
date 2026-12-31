# Summary input bundle

The AI summary will read one bundle per area: the weather models, the avalanche forecast, observations and the forecast discussion for today plus 2 days (MEDI-180, [ADR-0074](../architecture/adr/0074-summary-input-bundle.md)). Users see nothing yet; nothing calls the builder.

## What is in it

- **Weather** (Open-Meteo): for each of the 8 models and each day, the day's snowfall, highest gust and main wind direction (the mean of its hourly directions as unit vectors), and four 6-hour blocks (00:00, 06:00, 12:00, 18:00 local) of snowfall, highest gust and mean wind direction. A model day or block whose snowfall covers only some of its hours is marked `partial`, as its total is too low.
- **Avalanche** (avalanche.org, or Avalanche Canada for a Canadian point): danger by band with the day each rating is for (`date`, `validDay`), publish and expiry times, problems, the bottom line, discussion, summaries, notices and travel advice.
- **Discussion** (US): the NWS office's Area Forecast Discussion.
- **Warnings** (US): the [NWS warnings and watches](us-weather-warnings.md) in force at the point, in the alerts section. An avalanche one is left out when the avalanche forecast's notices have it.
- **Town forecast and alerts** (Canada): Environment Canada's nearest town forecast and the alerts that hold the point.
- **Observations** (Canada): up to 10 Avalanche Canada public reports from the last 7 days within 50 km. US zones have no source yet and are marked missing.

CAIC's Regional Discussion is never in it: the summary is shared, and that text is for a few named accounts only ([ADR-0144](../architecture/adr/0144-caic-regional-discussion-for-named-accounts.md)).

## Missing data

A source that fails or has nothing marks its section `missing` with a fixed reason, such as "the source failed" or "not covered by this source". A number with no value is `null`, never 0; a model that sent no gusts has a `null` gust.

## Limits

Every free text is plain text marked `untrusted`, cut at its limit and marked `truncated` when cut: 12,000 characters for the NWS discussion, 4,000 for forecast text, 1,500 for a problem, 2,000 for an alert, 1,000 for a town forecast period, 500 for a report. Lists are capped (6 problems, 6 alerts, 10 reports and so on). See `apps/api/internal/summary/bundle.go`.

## Share key and hash

`shareKey` is the same for every point that rounds to the same forecast point (0.01 degree, as the Open-Meteo cache rounds) and has the same time zone and avalanche zone. The avalanche zone is looked up at the exact point; every other source is asked about the rounded point, so points with one key get the same content, but for the elevation, which the key leaves out ([ADR-0117](../architecture/adr/0117-avoid-list-in-code-and-fewer-summary-calls.md)). `hash` is the SHA-256 of the bundle without the key and hash, so the same inputs always give the same hash. Neither holds a user, an area name or a fetch time.
