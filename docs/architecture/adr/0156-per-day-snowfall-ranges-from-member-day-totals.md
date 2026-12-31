---
title: Per-day snowfall ranges come from each member's day total
status: proposed; its 23 or 25 hours on a clock change superseded by ADR-0249
date: 2026-12-30
---

# ADR-0156: Per-day snowfall ranges come from each member's day total

Adds to [ADR-0052](0052-ensemble-probabilities.md) and [ADR-0130](0130-five-ensembles-in-two-requests-for-14-days.md). Their rules for totals, missing values, percentiles, equal weight per model, the 14-day request and its cost are unchanged.

## Context

The forecast page will show days 8 to 14 as chances and ranges instead of single snow totals (MEDI-341; the page itself is a later ticket). `GET /weather/probabilities` already covers 14 local days (ADR-0130), but per day it gives only the chance of at least 1, 6 and 12 inches. Ranges exist only as hourly running totals from the first hour. One day's range can't be read off them: the p90 of the total at the end of a day minus the p90 at its start is not the p90 of that day's snowfall, since different members sit at each percentile.

## Decision

- **Each daily entry gets `snowfall`**: the 10th, 50th and 90th percentile of the day's snowfall, in inches, with `members`. It is taken across the members' own day totals, the same totals the snow chances use, so the range and the chances always agree.
- **The same rules as the chances.** A member counts only when it has a value for every hour of the day, and only when the answer has every hour of that local day. A day a model doesn't fully cover has `p10`, `p50` and `p90` null and `members: 0` for that model. The other models still answer, and the combined range uses only the models that cover the day, each weighted equally.
- **Three percentiles, not five.** The page needs a low, a middle and a high per day; the hourly spreads keep all five. The domain keeps all five per day, so adding p25 and p75 later is a response change only.
- **No new request.** The ranges come from data Medi already asks for, so the cost stays at 24.6 and 20.6 weighted calls for the two 14-day requests (ADR-0130).

## Consequences

- Each daily entry grows by four numbers per model; for 14 days and six models (five plus combined) that is 336 more numbers in the answer.
- GFS days 11 to 14 come from its 0.5 degree ensemble (ADR-0130), so its ranges on those days are coarser than on days 1 to 10.
- The web client reads `snowfall` when present and treats a missing one, from an older API, as no range, so the API and web can ship in either order.
