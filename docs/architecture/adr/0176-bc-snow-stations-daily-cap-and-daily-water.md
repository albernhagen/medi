---
title: British Columbia's snow station adapter gets a daily call cap and one entry per day of measured water
status: proposed
date: 2026-12-30
---

# ADR-0176: British Columbia's snow station adapter gets a daily call cap and one entry per day of measured water

## Context

Forecast scoring needs measured snow water and precipitation from Canadian stations (MEDI-371). [ADR-0174](0174-bc-snow-stations.md) already added `internal/providers/bcsnow`, which reads British Columbia's Automated Snow Weather Station files from `www.env.gov.bc.ca` and the station list from `openmaps.gov.bc.ca`. It caches each file for an hour and the list for a day, caps bodies, times out after 20 seconds and refuses redirects off HTTPS. Two things were missing:

- No cap on calls per day. The caches bound normal use, but a source that keeps failing is retried every minute per file, up to about 7,000 calls a day per process.
- `DailyWater` left out a day with no reading, so a caller could not tell a gap from the end of the data.

The ticket asked for a new `bcasws` package behind the MEDI-344 measurement port (`measuredwater.Provider`). That port is SNOTEL's shape: it returns `snotel.Station` and `snotel.StationData`, and the domain keeps only stations whose network code is `SNTL`. A British Columbia adapter behind it would have every station dropped by the domain, and changing the domain is out of the ticket's scope.

## Decision

- **Extend `bcsnow`, don't add a second adapter.** A second package would download the same files into a second cache and spend the same hosts' calls twice. `bcsnow` stays behind `snowpack.HourlyNetwork`, whose `DailyWater` call is the measured-water read for British Columbia stations. It imports the domain and no route or handler code, so the nearby-stations route and a later scoring adapter share one instance.
- **A daily call cap.** `bcsnow.DailyCallCap` is 300 calls per UTC day, counted per API process across both hosts. Normal use is at most 97 (4 files an hour and the list once a day). Over the cap, the adapter makes no call and returns `ErrDailyCap`, whose text says the cap was reached, until the next UTC day. The refusal is logged once a day.
- **Retries back off.** A failure is kept 1 minute, doubled for each further failure in a row of the same file or list, up to 1 hour; a success resets it. A source that is down all day costs at most about 29 calls per file and 145 in all, so it cannot use up the cap, and the first retry after it recovers gets through. The API runs at most 1 Cloud Run instance (`maxInstances = 1` in `infra/prod/services.tf`, checked by `infra/prod/tests/services.tftest.hcl`), so the per-process cap is the total, apart from restarts.
- **One entry per day.** `DailyWater` returns every UTC day from the station's first valid reading to the files' newest day, at most 366 days. A day with no valid snow water or precipitation reading has a nil value, never 0. Values stay in inches, converted from the files' millimetres at the edge as ADR-0174 decided.

## Consequences

- A failing source costs at most 300 calls a day per process instead of about 7,000.
- A source that fails all day costs at most about 145 calls, under the cap.
- Once the cap is reached, British Columbia's stations show as a failed source in `GET /snow/stations` until 00:00 UTC.
- A scoring adapter can read British Columbia's daily water through `HourlyNetwork.DailyWater` and see gaps as missing days. Wiring it into `measuredwater` or `forecastscore` needs a later change to those domains, since their ports are SNOTEL's shape.

## Alternatives considered

- **A new `bcasws` package behind `measuredwater.Provider`.** The domain filters to SNOTEL stations, so it would read nothing, and it would duplicate `bcsnow`'s downloads.
- **A shared cap in Firestore, like Open-Meteo's.** Needs a store and a write per call for a source with no stated limit; a per-process cap is enough to stop runaway retries.
- **Return millimetres.** Every other value in the port is in inches and SNOTEL reports inches; one unit keeps the scoring rule the same for both networks.
