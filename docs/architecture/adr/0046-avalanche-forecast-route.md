---
title: The API serves avalanche forecasts with cleaned text, server-side expiry and an in-memory cache
status: accepted
date: 2026-12-25
---

# ADR-0046: The API serves avalanche forecasts with cleaned text, server-side expiry and an in-memory cache

## Context

MEDI-101 opens the existing avalanche service to clients through `GET /avalanche/forecast`. avalanche.org's forecast text is HTML written outside Medi, its terms forbid changing a forecast's intent, and the brief says Medi must follow each forecast's publish and expiry times. The API had no cache, and its avalanche.org client had no timeout or size cap.

## Decision

- The domain (`internal/avalanche`) cleans every HTML text field with an allowlist built on `golang.org/x/net/html` (already in the module graph): basic formatting tags, no attributes, links only to `http(s)` addresses. Words and ratings pass through unchanged.
- The domain decides expiry against an injected clock. An expired forecast, or one with no expiry time, keeps its text but carries no danger ratings.
- "No rating" stays its own state (`DangerNone`, reported by `Rated()`), and the API returns it as a null level, never level 0.
- Results are typed errors: `ErrNoZone` and `ErrNoForecast` (with `ErrOffSeason`) are answers, `ErrSourceFailed` is a failure. The handler maps them to 404 with a code and 502 with `source_failed`.
- Live answers for one zone at each of the 29 centers on 2026-12-25 showed three cases an empty or missing forecast would hide:
  - Five centers' product was a `summary`: text with no ratings. It is returned as `kind: summary`, not as "no forecast".
  - Utah sends an id, times and a link, with no ratings or text. It is returned with `linkOnly: true` and the zone's one rating from avalanche.org's map, so it can't read as "no danger".
  - The Adirondacks published a current forecast while still marked off-season. The mark counts only when nothing current is published.
- The service caches in memory: the zone map for 1 hour, a forecast for 15 minutes but never past its expiry, at most 256 forecasts. A failure, or an answer with no current forecast, is kept for 1 minute, and requests that arrive together share one fetch. The nac client gets a 15-second timeout and body caps.
- The handler has its own camelCase response types, so the domain model can change without changing the API.

## Consequences

- Clients get text that is safe to render as basic HTML, but should still sanitize it themselves.
- Each API process has its own cache; a restart or a second instance fetches again. That is fine for one small Cloud Run service and a few users.
- A center that omits an expiry time shows no danger rating. If that turns out common, revisit with that center's publish rules.
- MEDI-76 adds Canada behind the same route and response types.
