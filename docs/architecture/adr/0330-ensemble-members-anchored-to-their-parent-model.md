---
title: Split every model's and ensemble member's water by temperature, and anchor each ensemble to its parent model
status: proposed
date: 2026-12-31
---

# ADR-0330: Split every model's and ensemble member's water by temperature, and anchor each ensemble to its parent model

Supersedes the rain or snow split of [ADR-0123](0123-eight-forecast-models-in-two-open-meteo-requests.md) (Open-Meteo's `snowfall / 7`) and the split rules of [ADR-0317](0317-another-elevation-starts-from-the-places-own-snow.md) for every model but NBM and RRFS, and for the ensembles. Amends [ADR-0052](0052-ensemble-probabilities.md) and [ADR-0219](0219-terrain-adjusted-snow-chances.md): the default chances and bands come from anchored members.

## Context

On the snow chart the chance bands sat well below the model lines (MEDI-853). For the storm of January 2 and 3, 2027 at Red Mountain Pass, checked on 2026-12-31:

- **Water.** The five ensembles' mean water was 0.52 in, from 0.21 (GEM) to 0.62 (ECMWF). The single models' was 0.78 in. The ensembles run on grids of about 25 km and more, which flatten the mountains.
- **Rain or snow.** Open-Meteo's snowfall for the GFS ensemble held 83% of its water, because its coarse grid is warmer there. For single GFS it held 100%.

## Decision

- **One split, by temperature.** An hour's snow water is its water times the snow share at the median temperature of the models in consensus: 1 at 32°F or colder, 0 at 38°F or warmer, a straight line between. It applies to every ensemble member and every single model but NBM and RRFS, which keep their own snowfall. At another elevation the same rule reads the temperature there. An hour with no temperature keeps Open-Meteo's split; one with no water value uses the water in its snowfall; one with no snowfall value has none.
- **Anchor per local day.** For each ensemble and local day, factor = parent's water / ensemble's mean water, over the hours both have, limited to 0.5 to 2.5. It is 1 when either is under 0.05 in. Every member's water in those hours, and so its snow, is multiplied by it before totals, percentiles and chances. Hours with no parent water stay raw, so a few hours before the end of the parent's run don't set the rest of that day.
- **Parents:** GFS ensemble to GFS, ECMWF to ECMWF IFS, GEM to GEM, ECMWF AI to AIFS, GFS AI to AIGFS, as for the station factors.
- **Station factor after the anchor.** It was fitted to the parent model's water, so it multiplies anchored members, once.
- **API.** The existing fields now hold the anchored numbers. `daily[].anchorFactor` gives each ensemble's factor, and `rawSnowTotal`, `rawPrecipitationTotal`, `rawSnow` and `rawSnowfall` the raw members' numbers.
- **Benchmark records stay raw.** They score each ensemble's own forecast, so they are not anchored. Their snow uses the new split.

## Consequences

- For that storm, with members built to the measured means, the middle of all five ensembles goes from 8.4 in to 11.7 in, against 12.8 in for the mean of the single models in consensus. No live ensemble answer was recorded, so the test's spread across members is made up: even, or skewed so the median is 6% under the mean, as in the recorded ECMWF ensemble for December 25 and 26 at Grand Mesa. Skewed, the middle is 12% under the single models. With a median 10% or more under the mean it would miss the 15% goal: the anchor sets each ensemble's mean, not its median.
- No new Open-Meteo call: the parents' water is in the forecast the page already asked for.
- An ensemble no longer shows that it disagrees with its parent about the amount. Past about day 7 one model run is a weak guide, so there the anchor can move a good ensemble mean toward a bad run, by at most 2.5 times. The raw numbers are in the answer to check this against measurements.
- Freezing rain (rain falling through a cold layer at the ground) now counts as snow at 32°F or colder, for every model but NBM and RRFS. Medi is for snow in the mountains, where it is rare.
- Snow totals on the page, the Areas table, the daily email and the daily records change a little where Open-Meteo's split differed. Records from before are not worked out again.
- The answer grows by 12 hourly series, about 260 KB of JSON for 14 days by ADR-0266's estimate, plus the day values.

## Alternatives considered

- **Anchor over a storm window.** The API has no storm windows; the page finds them. A day's factor also keeps the band and the day's chances on the same members.
- **One factor for all 14 days.** A wet week would set the level of a dry one.
- **Anchor every ensemble to the average of the single models.** The five ensembles would then agree on the amount, and "all together" would lose the spread between models.
- **Leave out GEM's ensemble or weight it less.** It hides one symptom and leaves the other four low.
- **Send the raw numbers only on request.** A second shape of the answer, and a setting, for a number that is cheap to send.
