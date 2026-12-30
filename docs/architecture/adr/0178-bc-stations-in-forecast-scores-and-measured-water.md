---
title: British Columbia's snow stations join forecast scores and the nightly measured water
status: proposed
date: 2026-12-30
---

# ADR-0178: British Columbia's snow stations join forecast scores and the nightly measured water

## Context

Forecast scores ([ADR-0160](0160-forecast-scores.md)) and the nightly measured water ([ADR-0148](0148-measured-snotel-water.md)) use SNOTEL only, so a Canadian area gets no score. [ADR-0176](0176-bc-snow-stations-daily-cap-and-daily-water.md) gave the `bcsnow` adapter a daily call cap and a `DailyWater` call (one entry per UTC day, a missing day nil) so a later change could score against British Columbia's Automated Snow Weather Stations. It noted that both domains' ports were SNOTEL's shape. MEDI-373 asks for that change, with no new route, page or store, and no new Open-Meteo call. The Alberta spike ([MEDI-372](../../spikes/MEDI-372.md)) found no Alberta feed Medi can read.

## Decision

- **A second network behind each domain's own port, not a new adapter.** `forecastscore.Station` and `measuredwater.Day` get a `Network` (`SNOTEL` or `BC snow station`). `measuredwater` gets a `BCProvider` port and `forecastscore/sources` a `BCNetwork` port; both are the `Stations` and `DailyWater` calls `bcsnow.Client` already has. The API passes the same `bcsnow.Client` instance to the snow stations route and the scores, so they share one download of each file and one daily cap. The digest job builds its own client.
- **SNOTEL first.** The scores use a British Columbia station only when no SNOTEL station is within 25 miles, so no US area's station or score changes. The nightly job, which stores rather than scores, records both the nearest SNOTEL station and the nearest British Columbia station, each within 15 miles and 1,500 ft of the area.
- **Only near the province.** Both ask the British Columbia source only for a point inside the box `snowpack.InBCArea` already uses for `GET /snow/stations`. A US point makes no call there.
- **MEDI-344's rule, in UTC days.** A British Columbia station's day is a UTC day, the day `DailyWater` dates its readings in. Its water is the larger of the gauge gain and the pillow gain, each the day's reading minus the previous day's, floored at 0; the pillow alone where there is no gauge; missing when neither has two readings. The scores use the same rule (SNOTEL's scores keep using the daily `PRCP` element). The forecasts are summed over the same UTC days.
- **Distinct IDs.** A British Columbia station's `Triplet` is `BC:{id}`, such as `BC:2A06P`, so it never shares a score cache key or a `measuredWater` document with a SNOTEL station.
- **Benchmark sites.** `measuredwater.BenchmarkSites` lists fixed points recorded every night whether or not anyone saved an area there. It holds Rogers Pass (MEDI-351) with its elevation, so it needs no elevation lookup and no Open-Meteo call.
- **Licence.** A score against a British Columbia station credits the province's source with the Open Government Licence - British Columbia statement in `sources`, and the page shows it.
- **Alberta.** No Alberta source. The forecast page says Alberta is not covered, with no call.

## Consequences

- A British Columbia area gets scores from the same route as a US area, with `station.network` and the licence in the answer.
- A Canadian area costs the same one Open-Meteo Previous Runs request per station a day as a US area, from the same tenth of the budget. No new Open-Meteo call path is added.
- The nightly job may call `www.env.gov.bc.ca` and `openmaps.gov.bc.ca` from the digest's Cloud Run job, not only from the API: at most the 4 files and the list a run, under the client's own cap of 300 calls a UTC day. The cap is counted in memory, per process: the API and the digest job each have their own 300, and a restart or a second API instance starts a new count. The worst case a UTC day is 300 calls for each running API instance and each restart, plus 300 for each digest run. A shared count in Firestore would make it one cap; this change does not add one.
- A British Columbia station near the border never replaces a SNOTEL one in the scores, even when it is closer.
- A run whose British Columbia list or station read failed is not marked complete, so a later digest run that day tries again.

## Alternatives considered

- **The nearest station from either network.** Better for a Canadian area near the border, but it would change some US areas' stations, which the ticket rules out.
- **Score from the stored `measuredWater` documents.** The scoring route reads its sources live today; moving it to the store is a separate change to both networks.
- **A per-network route or page.** The ticket asks for the same route and page.
