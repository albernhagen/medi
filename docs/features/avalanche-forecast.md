# Avalanche forecast for a point

`GET /avalanche/forecast?latitude=&longitude=` returns the US avalanche forecast for the zone that covers a point, from the avalanche.org API (MEDI-101). Canadian points get Avalanche Canada's forecast on the same route ([Avalanche Canada forecasts](avalanche-canada.md), MEDI-76).

## Product

- Latitude and longitude are checked as in `GET /location/forecast-point`: both required, -90 to 90 and -180 to 180. A missing, non-numeric or out-of-range value gets a 400.
- A 200 answer has camelCase fields: `zone` (id as text, name, state, url), `center` (id, name, url, city, state), `author`, `issuedAt`, `expiresAt`, `expired`, `danger`, `problems`, `bottomLine`, `discussion` (the whole hazard discussion) and `forecastUrl` (the original forecast on the center's site).
- `danger` has one entry per day (`today`, `tomorrow`), each with `lower`, `middle` and `upper` bands. A band is `{"level": 1-5, "rating": "low" ... "extreme"}`, or `{"level": null, "rating": "noRating"}` when the center gave no rating. No rating is never level 0. Each band also has `display` and each day `date` and `label`: empty or null for avalanche.org. A Canadian forecast adds more fields and states ([Avalanche Canada forecasts](avalanche-canada.md)).
- Each problem has `name`, `rank` (1 is the primary problem), `likelihood` (`unlikely` to `almostCertain`, or null), `size` (`min` and `max` destructive size, or null), `locations` (each an `aspect` such as `northeast` and an `elevation` band such as `upper`) and `discussion`.
- `kind` is `forecast`, or `summary` when the center published text without danger ratings, as Mount Washington does early in the season. A summary keeps its whole text and has an empty `danger` list.
- `linkOnly` is true when avalanche.org has only the times and the link, because the center keeps its forecast on its own site. All of Utah is like this (seen 2026-12-25). `danger`, `problems` and the text are then empty, and `overallDanger` gives the zone's single rating from avalanche.org's map until the forecast expires. Show the link, never "no danger". Otherwise `overallDanger` is null.
- `expired` is worked out on the server: true once `expiresAt` has passed, or when the center gave no expiry time. An expired forecast keeps its text and problems but `danger` is an empty list, so no rating reads as current.
- `notices` has the zone's avalanche warning, watch or special bulletin when avalanche.org says one is in effect (MEDI-165). Its `kind` is `warning`, `watch` or `special`, and the page and the dashboard row name each in its own words: "Avalanche warning", "Avalanche watch", "Special avalanche bulletin". The page shows it above the ratings with the center's text, also for a link-only forecast (all of Utah), a summary and an expired forecast, because it has its own expiry time. When Medi can't read its text, `content` is empty and the page says so and links to the center.
- A point whose zone has no forecast at all (a 404 below) shows no warning, even when one is in effect.
- Text fields (`bottomLine`, `discussion`, each problem's `discussion`) are HTML with only basic formatting tags (`p`, `br`, `strong`, `em`, lists, headings, tables, `blockquote`) and links with an `http` or `https` address. Scripts and styles are removed with their content; event handlers, other attributes and other tags are removed and their words kept. No word or rating is changed: avalanche.org's terms forbid changing a forecast's intent.

- `endedToday` is today's danger once the center has published a forecast that starts tomorrow, as Colorado does at 4:30 PM (MEDI-885): `danger` (one day, always dated), `endedAt` (when the forecast it is from ended) and `until` (midnight in the point's time zone). Null otherwise, and when Medi saved none. Every other field is the new forecast's; its `danger` days for avalanche.org still count from the day the forecast is for. [How it is found](area-glance.md).

## Answers

A client can tell three cases apart:

| Case                                                                         | Status | Body                                                                         |
| ---------------------------------------------------------------------------- | ------ | ---------------------------------------------------------------------------- |
| A forecast or a summary                                                      | 200    | The forecast above                                                           |
| No zone covers the point                                                     | 404    | `{"error": "...", "code": "no_zone"}`                                        |
| The center is off-season and has published nothing current                   | 404    | `{"error": "...", "code": "off_season"}`                                     |
| The zone has no forecast now (nothing published, or another kind of product) | 404    | `{"error": "...", "code": "no_forecast"}`                                    |
| avalanche.org failed, timed out or sent too much                             | 502    | `{"error": "the avalanche forecast source failed", "code": "source_failed"}` |

This follows the three-way result from MEDI-72 (data, not covered here, failed; see [location lookup](location-lookup.md)).

## Architecture

- `apps/api/cmd/api/avalanche.go` is the entry point: it parses the query, calls `avalanche.Service.GetForecast` and maps the domain forecast to its own response types.
- `apps/api/internal/avalanche` (domain) checks the coordinates, finds the zone in the zone map, fetches its forecast, decides expiry against an injected clock (`now`), cleans the HTML (`sanitize.go`) and maps no rating (avalanche.org's `-1`, `0` or null) to `DangerNone`, which `Rated()` reports as unrated.
- Caching (`internal/ttlcache`, shared with the NWS discussion), in memory per API process: the zone map for 1 hour (one entry); each zone's forecast for 15 minutes but never past its own expiry time, at most 256 forecasts. A failure, or an answer with no current forecast, is kept for 1 minute. Requests that arrive together share one fetch.
- Warnings (`warnings.go`, MEDI-165): the zone map's `warning.product` only names the product. The recorded map (2026-02-20) has `{"product": "warning"}` on 13 zones, with no text or times, so the text and expiry time come from a second request, `/v2/public/product?type=<product>`, made only for a zone the map flags. A new warning can take up to an hour to show, as the zone map is cached that long. The text is cached for 15 minutes but never past the warning's expiry time, at most 256 entries; a failure is kept for 1 minute.
- Not seen live yet: the second request's answer, and the map's words for a watch and a special bulletin (Medi reads `watch` and any word starting with `special`). So Medi quotes the answer only when it has an id and the product type asked for, and otherwise shows the warning without its text. A word Medi doesn't know is logged and not shown.
- The [avalanche zones](avalanche-zones.md) route asks the same map-layer call through its own shared copy: at most once every 30 minutes, or once a minute while avalanche.org fails. With this route's hourly zone map, that is at most 3 map-layer calls an hour while avalanche.org answers.
- `apps/api/internal/providers/nac` (adapter) calls avalanche.org with a 15-second timeout, caps the zone map at 16 MB and a forecast at 2 MB, and reads at most 512 bytes of an error body.
- Decision: [ADR-0046](../architecture/adr/0046-avalanche-forecast-route.md). Security: [avalanche forecast](../security/avalanche-forecast.md).
