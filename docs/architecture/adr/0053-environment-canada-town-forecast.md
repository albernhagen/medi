---
title: Canadian points get Environment Canada's nearest town forecast and alerts, decided offline by time zone
status: proposed
date: 2026-12-25
---

# ADR-0053: Canadian points get Environment Canada's nearest town forecast and alerts, decided offline by time zone

## Context

Medi covers the US and Canada. US points get the NWS Area Forecast Discussion (`GET /weather/discussion`). NWS answers 404 for Canadian points, and Environment Canada publishes no matching discussion. Its open data API (`api.weather.gc.ca`, no key) has town forecasts (`citypageweather-realtime`, marked experimental) and weather alerts (`weather-alerts`). Avalanche Canada's Mountain Weather Forecast has no API.

Environment Canada's licence asks for the credit "Data Source: Environment and Climate Change Canada", forbids altering alert content or intent, and forbids suggesting official status. Its usage policy asks for fewer than 86,400 requests a day, a meaningful User-Agent and no no-cache headers.

## Decision

- **A new route and provider.** `GET /weather/town-forecast` beside `GET /weather/discussion`, on a new adapter `internal/providers/eccc` and a new domain service `weather.TownForecastService`. The NWS route is unchanged.
- **In Canada, offline.** A point is in Canada when its IANA time zone, from the existing offline `tzf` lookup, is one used only in Canada. Elsewhere the route answers 404 `not_covered` without an outbound call. This avoids a reverse geocode call per request.
- **Nearest town by growing boxes.** Ask for towns in boxes of half-height 0.25, 0.75, 1.5 and 3 degrees of latitude. Stop at the first box that must hold the nearest town (great-circle distance); at the last box take the nearest found. At most 4 calls per cell.
- **Quote, don't convert.** Town text is returned word for word in metric units, by town, with distance and issue time; never as the forecast for the point. Alert text is unchanged.
- **Alerts for the point only.** Ask with the point's cell as the box. Keep alerts whose polygon holds the point, whose status is not "ended" and whose expiry has not passed. Merge copies of one alert across areas.
- **Two parts, two statuses.** The town forecast and the alerts are fetched and cached apart (15 and 5 minutes, failures 1 minute) and reported apart, so one failing never hides the other. Failed alerts have no list.
- **Share calls by cell.** Lookups are cached per 0.1-degree cell, about 11 by 7 km. The cache keeps every town and alert that matters anywhere in the cell, and the answer is worked out for the exact point, so sharing never changes it.
- **Caps.** 8 MB and 2 MB body caps, and 15,000 town and 15,000 alert requests per UTC day in the client, counted apart. An answer with fewer features than matched is a failure.
- **Mountain Weather Forecast is a link only.**

## Consequences

- Canadian points get local text and alerts the page can show beside the models.
- If the time zone map wrongly places a point near the border, the route answers for the wrong country. Checked: Point Roberts and Skagway count as US, Creston and White Pass's Canadian side as Canada.
- The town collection is experimental; a shape change shows as a failed town part, not a crash.
- Each new cell can cost 5 calls until the API gets a per-client rate limit (R3, R-MEDI-75).

## Alternatives considered

- **Reverse geocode with OpenStreetMap for the country.** Exact, but one more uncached outside call per request, and Nominatim limits use.
- **One large box for towns.** Fewer calls in the north but large answers in the south, and still no bound on how far the nearest town is.
- **Fetch all alerts and filter.** 284 alerts and 1.4 MB per call.
- **Scrape the Mountain Weather Forecast.** No API and no permission found.
