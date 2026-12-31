---
title: The AI summary reads one bounded input bundle per forecast point and avalanche zone
status: proposed; its elevation in the share key superseded by ADR-0117, its bundle version in the share key and its rounded point for every other source by ADR-0308
date: 2026-12-27
---

# ADR-0074: The AI summary reads one bounded input bundle per forecast point and avalanche zone

## Context

The AI summary (brief item 5) needs one input per area. Claude spend is capped at about $5 a month for about 10 users with several areas each, so the input must be small, and areas that share a forecast must share one summary. The forecast data comes from five sources Medi already reads: Open-Meteo, NWS, avalanche.org, Avalanche Canada and Environment Canada. Forecast and discussion text is written by people outside Medi and could try to steer the model (threat model R1). CAIC's Regional Discussion is for one account only ([ADR-0068](0068-caic-regional-discussion-for-one-account.md)), and a shared summary would leak it to everyone.

## Decision

- A new domain package, `apps/api/internal/summary`, builds the bundle. It defines its own ports (`ForecastSource`, `DiscussionSource`, `AvalancheSource`, `TownForecastSource`, `ObservationSource`), which the existing weather and avalanche services already satisfy. It imports no provider adapter.
- The bundle covers today plus 2 days in the point's time zone: each model's day totals and four 6-hour blocks of snow, highest gust and wind direction; the avalanche danger by band with the day each rating is for, the forecast's publish and expiry times, problems and text; observations; and the NWS discussion. A point in a Canadian time zone gets Environment Canada's town forecast and alerts and Avalanche Canada's public reports in place of NWS. US zones have no observation source yet, and the bundle says so.
- A source that fails or has nothing is marked missing with a fixed reason, never its error text. A missing number is JSON `null`, never 0.
- Free text is reduced from HTML to plain text, stripped of control characters and invisible format characters (Unicode Cf), marked `untrusted` and cut at a limit per field (12,000 characters for the NWS discussion, 4,000 for forecast text, less for the rest). Lists are capped too. The Aspen fixture bundle is about 14 KB.
- Links are kept only when they are http(s) and at most 500 bytes.
- The share key is a hash of the forecast point, rounded as the Open-Meteo cache rounds it (0.01 degree, whole meters), its time zone, and the avalanche source, center and zone. The zone is looked up at the exact point, because rounding could move an area by a zone border into the wrong zone. Every other source is asked about the rounded point, so areas with one key get one content. The content hash is SHA-256 of the bundle's JSON without the key and the hash, so the same inputs give the same hash.
- The package has no port for CAIC's Regional Discussion, and tests fail if any of its files imports the CAIC adapter or names that service, or if a source's answer type or the bundle gains a field or type for that text.
- The weather, town forecast and avalanche services gain constructors that take a clock (`...WithClock`), so the summary's tests build the real services on the existing fixtures without the real clock or the network.

## Consequences

- The next step, the summary itself, can cache one answer per share key and skip Claude when the hash hasn't changed.
- Nothing calls the builder yet; no route, job or call budget changes.
- The town, alerts, reports and NWS office are those of the rounded point, up to about 800 m from the area. An alert whose border runs between the two can be missed in the summary or shown in error; the forecast page still asks for alerts at the exact point.
- `Build` expects the point's time zone, which the location service always sets (it fails the lookup without one). Days and country follow it.
- An area whose avalanche source fails gets a different key from one whose source answered, so a summary built on missing data is never shared with one built on full data.
- Adding a field changes every hash; `BundleVersion` changes with the shape.
