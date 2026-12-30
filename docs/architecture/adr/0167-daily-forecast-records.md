---
title: Keep a daily record of each model's forecast for every saved area
status: proposed
date: 2026-12-30
---

# ADR-0167: Keep a daily record of each model's forecast for every saved area

## Context

To say which model does well where, Medi needs what each model forecast 1, 2 or 10 days before a storm, next to the water measured on the day (ADR-0148). It keeps no old forecasts: saved Open-Meteo answers are deleted after 24 hours (ADR-0115). A forecast that is not written down on its day is lost.

## Decision

- **A new command, `apps/api/cmd/forecastcheck`,** over the domain package `internal/forecastcheck`, runs once a day as the Cloud Run job `medi-forecast-check`. Its ports are `Areas`, `Answers` and `Store`.
- **It reads only forecasts Medi already saved.** It has no Open-Meteo client, so it can't spend from the daily budget. It starts at 07:50 Denver time, after the digest's last run at 07:30 has fetched the forecast for each area it emails.
- **It finds an answer by the start of its key,** the kind of answer and the rounded point, and takes the newest from the last 24 hours. The full key also holds the elevation, which would need an outside lookup. Two people's areas in one rounded point can have different elevations; the water is the same, and the record says which elevation the snow is for.
- **All saved areas come from one query over every `areas` subcollection,** not from the invite list and the sign-in accounts as in the digest. The job's account then needs Firestore only.
- **One document per rounded point and issue date,** `forecastRecords/{latE2}_{lonE2}_{YYYY-MM-DD}`, replaced by a rerun that day. A later day's run never replaces it: when the newest saved forecast is from the evening before, it is stored only if that date has no record. The issue date is the local date, in the answer's time zone, on which it was fetched, and is day 0. Days 0 to 14 are kept.
- **Water, and snow as the page shows it** (ADR-0109), as one total per model and day. A model is left out of a day unless it has every hour of it.
- **Records never expire.** `firestore.rules` refuse every client, and the `models` field has no index, because Firestore would otherwise write about 500 index entries a record.
- **One failed run sends an email,** because the day can't be recorded later.
- **`deploy-job.sh`** (ADR-0153) updates this job too. If that fails, the deploy only warns.

## Consequences

- One document of about 10 KB per point and day: 30 points make about 110 MB a year.
- This is a new data store and replaces none: nothing else keeps old forecasts.
- An area nobody opened and the digest didn't email that day has no record for it. That is accepted.
- The snow totals follow the ratio method of their day. If the method changes, older snow totals don't; water is not affected.
- A fifth Cloud Scheduler job. Google gives 3 free per billing account and charges $0.10 a month for each other one. The run itself fits Cloud Run's free tier.
- Rejected: a step in the digest, as for measured water (a failure there never shows in the exit code, and the digest covers only people it emails); copying the hourly answers whole (about ten times the size for data the scores don't use); asking Open-Meteo for past forecasts instead (it spends calls, and only reaches 7 days ahead).
