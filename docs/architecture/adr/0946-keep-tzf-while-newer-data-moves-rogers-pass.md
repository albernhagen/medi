---
title: Keep tzf v1.0.2 while newer data puts Rogers Pass on Mountain time
status: proposed
date: 2027-01-01
---

# ADR-0946: Keep tzf v1.0.2 while newer data puts Rogers Pass on Mountain time

Ticket MEDI-944.

## Context

Medi looks up a point's time zone offline with the `tzf` library. The zone sets which calendar a place's days are dated on.

`tzf` v1.0.2 answers `America/Vancouver` for the Rogers Pass highway summit. The ticket reports, from PR #843's `check-go` log, that `tzf` v1.2.5 fails three tests that expect that answer. The build did not repeat that run. The 2026 boundary data answers `America/Edmonton` there (checked on the npm packages `tzf-wasm` 2.0.3, data 2026f, and `geo-tz` 8.1.11, not on v1.2.5 itself).

[Parks Canada](https://parks.canada.ca/pn-np/bc/glacier/visit/heures-hours) says Glacier National Park, which holds the pass, is on Pacific time. East of the park, [the Town of Golden](https://www.golden.ca/node/1555) stays on Mountain time. Both pages were found by web search while the ticket was refined; the build could not open them.

## Decision

- Stay on `tzf` v1.0.2 and take the other library updates.
- A test pins the zone at the pass, at its snow station and in Golden.

## Consequences

- Other places whose time changed since v1.0.2's data keep the old answer.
- A `tzf` update that moves the pass fails `check-go`. This includes the weekly grouped update until Dependabot is told to skip `tzf`. Revisit this decision if Parks Canada has changed.

## Alternatives considered

- **Take v1.2.5 and change the site's zone.** Medi would date the pass's days by the wrong clock.
- **A hand-written correction for the pass.** One more map to keep, with its own edges.
