---
title: Store measured SNOTEL water each day for stations near saved areas
status: proposed
date: 2026-12-30
---

# ADR-0148: Store measured SNOTEL water each day for stations near saved areas

## Context

To score forecasts later, Medi needs the water that actually fell each day near each saved area (MEDI-344). SNOTEL stations (the USDA's automatic snow stations in the western US and Alaska) report two daily values that fit: PREC, the gauge's precipitation so far this season, and WTEQ, the water held in the snowpack on the snow pillow. Medi already calls their AWDB REST API for snow depth (ADR-0077). Each value is the end-of-day reading. The gauge under-catches snow in wind; the pillow misses rain that runs off and loses water to melt. Nothing stores either value today.

## Decision

- **A new domain package, `internal/measuredwater`.** It owns the rule and its ports: `Provider` (AWDB, implemented by `snotel.Client`), `Elevations` (the ADR-0061 lookup), `Store` and `RunLog` (Firestore, implemented by `internal/measuredwater/firestorewater`).
- **The rule.** A date's gauge gain is PREC(date) minus PREC(previous date), and its pillow gain is WTEQ(date) minus WTEQ(previous date). The measured water is the larger of the two, floored at 0. With one gain known it is that gain, floored at 0. With neither it is missing, stored as null, never 0. A reading that is null, not a finite number or below 0 is missing.
- **Matching.** Each saved area gets the nearest active SNOTEL station within 15 miles and within 1,500 ft of the area's elevation. The area's elevation comes from the location service the digest already uses (USGS, then Open-Meteo within the shared daily budget, ADR-0061), so a point the emails looked up costs nothing more. An area with no such station gets none, and the run logs it and goes on. The match is worked out on each run and not stored.
- **The calls.** One station list call, then the matched stations in batches of up to 25 triplets a call, asking for WTEQ and PREC over 8 days (7 dates, each with its previous date), ending yesterday on each station's calendar. The client checks every triplet against `<id>:<state>:SNTL` and refuses a batch of 0 or more than 25 before it sends anything. A run makes at most `-awdb-cap` calls (default 10, at most 50), the station list included. At the cap it logs the stations left and stops calling, with no error. A failed call, or an oversized (over 2 MB) or malformed answer, skips that batch's stations and the run goes on.
- **Where it runs.** In the `digest` command, after the emails, with its own 45-second limit inside the run's 9 minutes. Its failures are logged and never change the digest's report or exit code.
- **Once a day.** The digest runs every 15 minutes each morning. A complete run (every person's areas read, every area looked up, every matched station stored, cap not reached) writes `measuredWaterRuns/{YYYY-MM-DD}` (the digest's date in America/Denver), and later runs that day skip the step. An incomplete run writes nothing there, so the next run tries again. When the log can't be read, the step runs anyway.
- **No missing day is written.** A date with neither gain is left out of the write, so a station outage or a late backfill can't replace a reading stored on an earlier run with null. A reader treats a date with no document as missing.
- **Elevation lookups have their own 20 seconds** of the step's 45. When they are used up, the run goes on with the stations matched so far and is not complete, so slow lookups can't stop every run before it stores anything.
- **The batched `/data` answer** was checked against the live service on 2026-12-30 for two stations with WTEQ and PREC: a list of stations, each with `stationTriplet` and a `data` list of elements with `stationElement.elementCode` and dated `values`, as the client reads it.
- **The collection.** `measuredWater/{triplet}_{YYYY-MM-DD}`, such as `713:CO:SNTL_2026-12-29`: one document per station and date, with `triplet`, `date`, `wteqGainIn`, `precGainIn`, `waterIn` (inches or null) and `recordedAt`. Each write is a full overwrite in a non-transactional commit, so a rerun replaces a day rather than adding one, and a reading AWDB fills in late is picked up within 7 days. Only the job's service account touches it; `firestore.rules` deny every client.

## Consequences

- Each station and date costs one small document, about 900 stations at most, so under 7,000 new documents a year in practice (one per matched station a day). Old documents stay.
- On a typical day the step makes 2 AWDB calls (the list and one batch), once.
- PREC resets at the start of the water year (1 October): that day's gauge gain is below 0 and the pillow gain decides.
- Rejected: storing the area-to-station match (it changes when an area is added; working it out each run costs no AWDB call beyond the list); one call per station (more calls for the same data); running the step before the emails (it could delay them); a separate Cloud Run job (needs infra changes and a new schedule for a step that takes seconds).
