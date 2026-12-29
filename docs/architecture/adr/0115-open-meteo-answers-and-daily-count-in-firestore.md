---
title: Save Open-Meteo answers and the API's daily call count in Firestore
status: proposed
date: 2026-12-29
---

# ADR-0115: Save Open-Meteo answers and the API's daily call count in Firestore

Updates [ADR-0048](0048-open-meteo-cache-and-daily-call-cap.md): its cache times, its cost formula and its in-memory count.

## Context

ADR-0048 kept Open-Meteo answers and the day's call count in the API's memory, for 1 hour. Cloud Run runs at most one API instance and scales to zero, so both are lost whenever the instance stops. The digest job has its own memory cache and shares nothing with the API. The memory cache held 100 answers of each kind in a 512 MB instance, and a decoded ensemble answer is several MB.

Andy (2026-12-29) asked that the data be saved and shared so Medi doesn't refetch it every minute or for each user.

Open-Meteo sends what a call cost in the `X-RateLimit-Cost` response header. Measured on 2026-12-29: 25 variables, 5 models and 16 days cost 14.29 (ADR-0048's formula counted 25); 14 days cost 12.5; 10 variables, 8 models and 14 days cost 8.0. An ensemble counts each member as a model: 4 variables and 103 members cost 41.2 for 7 days and for 14.

## Decision

- **Store port.** `openmeteo.Store` gets and puts one answer by request key: the raw Open-Meteo body and when Medi fetched it. The shared cache core (`pointCache`) uses it for the forecast, the ensemble and the dashboard's small snow and wind request.
- **Order.** Memory, then the store, then Open-Meteo, with one load per key at a time in a process. A stored answer under the cache time old is served and kept in memory. One between the cache time and the stale time is kept in memory as the fallback, and a call is made.
- **Request key.** The key names the version, the kind of answer, the rounded point, the days, the time zone, every hourly and daily variable and every model. A changed request has a new key, so an old answer is never read for it. The version (`v1`) changes when the request changes in a way the key does not show, such as its units.
- **Adapter.** `firestoreanswers` keeps each answer as the document `openMeteoAnswers/{SHA-256 of the key in hex}`, with `key`, `body` (gzipped), `fetchedAt` and `expiresAt` (fetch time plus 24 hours). A Firestore TTL policy on `expiresAt` deletes old answers; Terraform sets it up in `infra/prod/firestore.tf`: MEDI-324, PR 517, a separate PR because only Andy merges infra changes. Until that is merged and applied, no answer is deleted. A read whose saved `key` differs from the one asked for counts as no answer. A body over 700 KB gzipped is not saved: Firestore returns bytes as base64, and `firestorerest` reads at most 1 MiB. Measured answers are 8 to 100 KB.
- **Store failures.** A read is given 1 second and a write 1 second. A failure, a timeout or a body that does not decode is logged and the request goes on as if there were no saved answer, so a broken store adds at most 2 seconds.
- **Cache times.** Forecast and snow and wind: 3 hours (`MEDI_OPENMETEO_CACHETTL`). Ensemble: 6 hours (`MEDI_OPENMETEO_ENSEMBLECACHETTL`). Most models run every 6 hours. When a call is refused or fails, an answer up to 12 hours old is served (`MEDI_OPENMETEO_STALETTL`, at least both cache times). `FetchedAt` keeps telling the page its age, and the page's note that the data is old appears only past 3 hours. An answer starts at the local midnight before its fetch, so one fetched before the point's last midnight is not reused either, whatever its age: the page would show yesterday as its first day. It still serves as the fallback.
- **Memory.** 20 answers of each kind.
- **Digest.** The digest reads and writes the same store, so a morning digest reuses what the API fetched in the last 3 hours, and the API reuses what the digest fetched.
- **API daily count.** The API's `DailyBudget` also spends from a `SharedTotal`: `firestoreopenmeteo.NewAPI`, documents `apiOpenMeteoCalls/{YYYY-MM-DD}`, limit `MEDI_OPENMETEO_DAILYCAP` (8,000). When the count can't be read or written, no call is made and a saved answer is served when there is one, as the digest already does. The budget reserves a call's cost, waits for the Firestore count without holding its lock, and gives the cost back if the count refuses or fails, so a slow count never makes calls queue behind each other.
- **Cost.** `cost = max(1, variables × models / 10) × max(1, days / 14)`, not rounded. Medi's forecast counts 14.29, its ensemble 41.2 and its snow and wind request 2. The client logs the `X-RateLimit-Cost` header beside the estimate on each call.

## Consequences

- An API restart or a new digest run costs no Open-Meteo calls for points fetched in the last 3 hours (6 for ensembles).
- Every memory miss costs one Firestore read, and every Open-Meteo call one write. At Medi's size (about 10 users) that is a few hundred operations a day, inside Firestore's free tier.
- The Firestore count is whole calls: `firestoreopenmeteo` rounds each cost up, so 14.29 counts as 15 there. The cap is reached a little early, never late.
- The count adds one Firestore transaction to every Open-Meteo call, up to `SharedTotalTimeout` (5 seconds, retries included) when Firestore is slow. A store read or write is bounded at 1 second each.
- The API and the digest can both miss the store for the same point at the same moment and make two calls. One load per key holds only within a process.
- `Cached` and `CachedStale`, which the dashboard uses to reuse a full forecast, read memory only.
- Saved answers stay in Firestore until the TTL policy deletes them. Without the policy they pile up at one document per point and kind, overwritten in place.
- `apps/api/CLAUDE.md` still says the API's budget stays in memory. Only Andy merges that file, so MEDI-325 corrects it.
- The digest's and the API's caps add up to 9,500 a day, under the free tier's 10,000.
