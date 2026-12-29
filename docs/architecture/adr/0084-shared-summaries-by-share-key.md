---
title: One stored summary per share key, in Firestore, with a minimum age and a forecast check
status: proposed; its 3-hour minimum age and stored avoid list superseded by ADR-0117
date: 2026-12-27
---

# ADR-0084: One stored summary per share key, in Firestore, with a minimum age and a forecast check

## Context

The summary bundle has a share key: the same for every area with the same forecast point, time zone and avalanche zone, and a content hash that changes when any input changes (ADR-0074). Friends with areas in the same zone should see the same summary, and Claude spend is capped at about $5 a month, with at most 40 calls a day (ADR-0079). Nothing stores summaries today, so each request would need a call.

The bundle's inputs change often: a weather model run or a new observation changes the hash several times a morning. A new call for each change would spend the day's cap on small differences. But a stored summary must never outlive the avalanche forecast it was made from: its ride and avoid items read that forecast's ratings and problems.

## Decision

- **A port in the domain.** `internal/summary` owns `Store`: `Get(ctx, key)` returns the stored summary for a share key or not found, and `Put(ctx, stored)` replaces it. `Stored` holds the checked `Conditions`, the bundle hash it was made from (`InputHash`), when it was made (`MadeAt`) and the avalanche forecast it came from (`ForecastRef`: source, center, zone, kind, link-only flag, missing reason, published and expiry times). `summarytest.Store` is the in-memory fake.
- **A Firestore adapter.** `internal/summary/firestoresummaries` keeps each share key as the document `summaries/{shareKey}`, fields `summary` (the conditions as JSON text), `inputHash`, `madeAt` (a timestamp) and `forecast` (the ref as JSON text). `Get` is one document GET; `Put` replaces the whole document with one PATCH. Reads decode strictly: a missing field or an unknown key is an error.
- **When to call.** `summary.Service.Get(ctx, bundle)` serves the stored summary when its forecast is still current and either the hash matches or the summary is younger than the minimum age (`DefaultMinAge`, 3 hours). Otherwise it calls the existing `Writer` once and stores the result. A forecast is still current when the bundle's `ForecastRef` equals the stored one and its expiry is still ahead; a new publish time, another zone, or a forecast that can no longer be read all count as replaced.
- **No call while the bundle's own avalanche forecast is expired.** Some centers' forecasts end at midnight and the next one comes in the morning. A summary made in between would be out of date at once, so every request would make another call. The answer is `StatusOutOfDate`.
- **No avalanche forecast at all** (no zone, off-season, or the source failed): the summary covers the weather, `ApplySafety` drops every ride item, and it is stored and reused like any other. When the source recovers, the `ForecastRef` differs and a new summary is made.
- **One call per key at a time.** The service holds a lock per share key around the call, and reads the store again after taking it, so requests that waited get the summary the first one stored. Waiting ends with the request's context.
- **When no new summary can be made** (the daily cap, a failed call or an answer that fails the check): the stored summary comes back with its time (`StatusLast`) if its forecast is still current; if the forecast expired or was replaced, the answer is `StatusOutOfDate` with no summary and no suggestions; with nothing stored, `StatusNone`. The store is left unchanged.
- **The safety check runs again when serving.** A stored summary is passed through `ApplySafety` with the current bundle and clock before it is returned, so a ride item is dropped if today's ratings or problems no longer allow it.
- **Fail closed on reads.** If the store can't be read, `Get` returns an error and makes no call. If the store refuses the write, the new summary is still returned, with `ErrNotStored`.
- **One shared contract suite.** `summarytest.StoreContract` holds the store tests and the service tests that run on a store. The fake, the adapter on a fake Firestore server, and the adapter on the Firestore emulator (`-tags integration`) all run it.
- **Wiring waits for MEDI-185.** `cmd/api` builds nothing yet; the summary endpoint will build the service over `firestoresummaries.New` and the same Firestore client.

## Consequences

- A share key costs at most one call per 3 hours while its forecast stands, plus one each time the avalanche forecast is replaced or expires. Ten users with a few areas each, many sharing zones, stay well under 40 calls a day.
- That holds only while writes work. If Firestore accepts reads but refuses the summary's write, the next request calls again. This is accepted: the daily count is written to the same database before each call, so an outage of writes stops the calls too, and otherwise the cap of 40 bounds them.
- The lock is per API instance. Two Cloud Run instances can each make a call for the same key at the same time; the last write wins. Both calls count against the daily cap, so spend stays capped. A Firestore lease would close this if instances grow.
- A summary up to 3 hours old can be served while the weather inputs have moved on; the avalanche forecast behind it is always the current one.
- Each request reads one Firestore document; each new summary writes one. Both are well inside the free tier. Documents are a few kilobytes and stay until replaced; there is one per share key in use.
- The browser can't read or write `summaries`: `firestore.rules` already denies every client every path. The stored text is Claude's checked output, treated as display text only.
