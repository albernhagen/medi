---
title: Five ensembles, conventional and AI, in two Open-Meteo requests for 14 days
status: proposed; its two requests' variables and cost amended by ADR-0341 (temperature on both)
date: 2026-12-29
---

# ADR-0130: Five ensembles, conventional and AI, in two Open-Meteo requests for 14 days

Updates [ADR-0052](0052-ensemble-probabilities.md): its request, its 7 days, its three models, its wind speed and its cost. Its rules for totals, missing values, percentiles, chances, equal weight per model and the cache and cap are unchanged.

## Context

On 2026-12-29 Andy asked for the ECMWF and GFS AI ensembles in the snow chances, for chances by model, for 14 days to match the forecast, and to cut fields that don't earn their cost (MEDI-276). The AI ensembles are machine-learned models run many times, like the conventional ones.

Checked live the same day at Red Mountain Pass:

- `ecmwf_aifs025` (ECMWF AI, 51 columns with the control run) and `ncep_aigefs025` (GFS AI, 31) answer on the same ensemble host. Neither sends gusts, and GEM's gusts were already all null (ADR-0052).
- `gfs025` stops at 10 days. `gfs_seamless` gives the 0.25 degree GFS ensemble for 10 days, then the coarser 0.5 degree one, to 16. Its response key is `ncep_gefs_seamless`.
- All five had a value for all 336 hours of 14 days. 14 days cost the same as 7: `max(1, days / 14)` is 1 for both.

Open-Meteo counts each member column as a model ([ADR-0115](0115-open-meteo-answers-and-daily-count-in-firestore.md)), so a variable asked of a model that leaves it empty still costs as much as one it fills.

## Decision

- **Two requests, by whether the models send gusts.** Both hourly for 14 days, in inches and mph, in the point's time zone (`openmeteo.EnsembleRequests`):
  1. `gfs_seamless,ecmwf_ifs025` with `snowfall,precipitation,wind_gusts_10m`: 3 × 82 / 10 = 24.6 weighted calls.
  2. `gem_global,ecmwf_aifs025,ncep_aigefs025` with `snowfall,precipitation`: 2 × 103 / 10 = 20.6 weighted calls.

  Together 45.2, against 41.2 for the one 7-day request before. One request with all five models and three variables would cost 3 × 185 / 10 = 55.5.

- **Wind speed is dropped.** Gusts matter more for wind loading, and `wind_speed_10m` was a quarter of the old request. The response's `wind` arrays go; the page's probability wind row shows the gust bands and says "Gusts".
- **Both requests at once, through the same caching client.** The probability service asks for both in parallel. Each has its own cache entry and saved answer (the variables and models are in the key), and both spend from the ensemble's share of the daily budget.
- **One request may fail.** When one fails, or the daily limit refuses it, the answer has the other's models and a combined view of them. The route answers 503 only when the daily limit refused both. When both fail and one was not refused, it answers 502.
- **Merging.** The two answers' columns go onto one hourly time list: that of the answer that starts later, so running totals start at an hour both have (an answer served stale can start a day earlier), or, when both start together, the longer one. The other's columns line up by time, and an hour it lacks has no value. `FetchedAt` is the older answer's. A model whose run ends early keeps ADR-0052's rule: a day it doesn't fully cover has no chance.
- **Kind.** Each model in the response has a `kind`, `conventional` or `ai`, like the forecast's models. The combined view has none. The five ids are `GfsEnsemble`, `EcmwfEnsemble`, `GemEnsemble`, `EcmwfAiEnsemble` and `GfsAiEnsemble`, in that order.
- **Combined still weights each model equally**, now five of them. Gust bands and chances come from GFS and ECMWF only; the three models without gusts are left out of them, never counted as 0.

## Consequences

- A point not in the cache costs 45.2 weighted calls for the ensembles. The ensemble share of 4,000 a day (half of the default cap of 8,000) covers about 88 such points a day, against about 97 before.
- Days 11 to 14 of GFS come from the 0.5 degree ensemble, coarser than the rest.
- Combined snow numbers now have two AI models out of five, so they lean further from the conventional models than before. Choosing one ensemble on the page is left to a later UX ticket.
- The build sandbox could not reach the ensemble host, so the fixture for the second request has real GEM columns and hand-made AI columns (control run and 2 members each). `TestCaptureSnapshots/openmeteo_ensemble` refreshes both fixtures from the live host.
