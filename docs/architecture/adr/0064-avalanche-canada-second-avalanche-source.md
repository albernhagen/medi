---
title: Avalanche Canada is a second avalanche source, chosen by the point's country
status: accepted
date: 2026-12-26
---

# ADR-0064: Avalanche Canada is a second avalanche source, chosen by the point's country

## Context

Medi's avalanche forecast came only from avalanche.org, which has no Canadian zones (MEDI-76). Avalanche Canada's public API (`api.avalanche.ca`, no key) answers one point at a time with the forecast of Avalanche Canada, Parks Canada, Kananaskis Country or Avalanche Québec. Its model differs from avalanche.org's: text zone ids, dated days instead of "current" and "tomorrow", states such as early season that are not levels, its own band names, confidence and travel advice. Andy approved its use on 2026-12-26.

## Decision

- `internal/providers/avcan` is a second avalanche adapter. The avalanche service owns its port, `CanadaForecastProvider`, beside the avalanche.org ports.
- The service decides a point's country from its offline time zone (`timezone.IsCanadian`, the same rule the town forecast uses). It asks Avalanche Canada for Canadian points only. Its zones stop at the border (checked live at ten US points on 2026-12-26; only a sliver around Hyder, Alaska is covered), so a point elsewhere never depends on it. If the time zone lookup itself fails, it asks Avalanche Canada unless avalanche.org has a zone, so the failure can't show as "no zone". A Canadian point covered by both gets the Canadian forecast, with a link to the avalanche.org zone.
- The domain model widens instead of forking: zone ids become text; a day carries its date (worked out in the forecast's own time zone) and the center's day name; each band carries a state (`rated`, `noRating`, `earlySeason`, `unknown`) and the center's own words, and only a rated band has a level. The forecast gains its source, band names, confidence, travel advice, summaries, notices and message. avalanche.org forecasts leave the new fields empty, so their answer is what it was.
- A Canadian day before today in the forecast's time zone is dropped on the server, so a forecast that lasts for months never shows an old day as today. When the forecast names no known time zone, the point's own is used. All 72 rated days live on 2026-12-26 matched their weekday label this way.
- Avalanche Canada's answers are cached per point (rounded to 4 decimals): 15 minutes, never past expiry; a failure or a blank answer for 1 minute; at most 1,024 points.
- When the chosen source fails, the route answers `source_failed`; there is no fallback to the other source.

## Consequences

- One route and one response shape serve both countries; the page needs no country logic for avalanche data.
- The per-point cache means more outbound calls than avalanche.org's per-zone cache (R-MEDI-76 in [avalanche Canada security](../../security/avalanche-canada.md)).
- If Avalanche Canada adds a rating value Medi doesn't know, it shows with the center's own words and no danger colour.
