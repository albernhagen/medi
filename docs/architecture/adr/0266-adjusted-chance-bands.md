---
title: Return adjusted snow and water bands beside the raw ones, and draw the adjusted snow bands in a row of their own
status: proposed; the bands it calls raw are the anchored ones since ADR-0330
date: 2026-12-31
---

# ADR-0266: Return adjusted snow and water bands beside the raw ones, and draw the adjusted snow bands in a row of their own

Supersedes one rule of [ADR-0219](0219-terrain-adjusted-snow-chances.md), "Hourly percentiles (the chance bands) and gusts are not adjusted", for the snow and water bands. Gusts stay raw, and the rest of ADR-0219 stands.

## Context

An ensemble runs one model many times; each run is a member. ADR-0219 multiplies each member's water by a factor from a nearby snow station, but only for each day's chances. The bands on the snow total chart, percentiles of the members' running totals, stayed raw. With a factor, the page could show a high adjusted chance of 12 inches above a band that tops out lower. Andy had asked for both to be adjusted (MEDI-633).

## Decision

- **From the same members.** The adjusted bands are percentiles of the running snow and water totals of the scaled members that already give the adjusted day chances. Nothing is read or fetched again.
- **New fields.** `hourly.adjustedSnowTotal` and `hourly.adjustedPrecipitationTotal`, on each ensemble and on `combined`. `snowTotal`, `precipitationTotal` and `gust` don't change.
- **Left out when nothing is adjusted.** An ensemble with no factor has neither field. `combined` has them when at least one ensemble has a factor; members without one count as they are. The day fields still repeat the raw numbers in that case, as ADR-0219 says.
- **A row of its own on the page.** Under "Snow total", a chart headed "Snow total, adjusted for terrain" draws the adjusted snow bands on the raw chart's scale. Raw stays the main figure, and the model lines, which are raw, stay on the raw chart only.
- **Both or neither.** The page shows adjusted chances only with the adjusted bands. If either is missing or unreadable, it shows the raw numbers alone.

## Consequences

- With a factor for all five ensembles, the answer grows by 12 hourly series, an estimated 260 KB of JSON for 14 days. With no factor it is the size it was.
- No page draws a water band, so the web drops the adjusted one, and it is there for a later chart.
- With a factor, the raw snow total chart's scale also fits the adjusted bands, so its bands can look shorter than before.

## Alternatives considered

- **Replace the raw bands on the chart.** The raw chances would then disagree with the band, and the raw model lines could fall outside it.
- **Draw both sets on one chart.** Four overlapping bands behind up to eight lines can't be told apart.
- **A switch between raw and adjusted.** It adds a setting and hides one of the two numbers the reader needs to compare.
- **Send copies of the raw bands when there is no factor.** Every answer today would grow for nothing.
