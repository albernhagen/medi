---
title: Saved areas live under each user in Firestore, behind a port, with the limit checked in a REST transaction
status: proposed
date: 2026-12-26
---

# ADR-0067: Saved areas live under each user in Firestore, behind a port, with the limit checked in a REST transaction

## Context

Each user's saved areas feed the dashboard (MEDI-97), and later the AI summary and the daily email. MEDI-96 adds the areas and an API to list, create, rename and delete them. This is Medi's second Firestore store; ADR-0066 set the pattern with the invite list: a port, an adapter over Firestore's REST API, no client library (the build sandbox can't download `cloud.google.com/go/firestore`).

Each area will cost Open-Meteo calls every day, and the free tier allows 10,000 a day (ADR-0048). So the number of areas per user needs a hard cap that two requests at once can't pass. The invite list needed no transactions; areas do.

## Decision

- **One document per area, under its user:** `users/{uid}/areas/{areaId}` with `name`, `latitude`, `longitude`, `placeName` (the location service's name for the point) and `createdAt`. The area ID is 20 random letters and digits, made by the adapter, as Firestore's own clients do.
- **The user comes only from the token.** Handlers take the user ID from the sign-in middleware (ADR-0062), never from the request. A user ID that can't be a Firestore document ID (a slash, `.`, `..`, `__x__`, a control character, over 128 bytes) is refused with 403 `invalid_user`, so it can't name another path. Path segments are escaped in URLs.
- **Another user's area and a missing one answer the same 404.** Every read and write is under the caller's own `users/{uid}`, so another user's area is simply not there.
- **Rules live in the domain package `internal/areas`:** the name is trimmed, 1 to 60 characters, valid UTF-8 and has no control characters; the coordinates pass the location service's range checks and the point must be in the US or Canada (`location.ErrNotCovered`), looked up through the cached location service; at most 25 areas per user. The package owns the `Store` port and a `Locator` port, and imports no other Medi package; `cmd/api` adapts the cached location service to `Locator`, turning its errors into the areas package's.
- **The limit is checked twice.** The service lists the user's areas first, so a full user spends no location lookups. Then the adapter's create is one Firestore transaction: `documents:beginTransaction`, a read of the user's document `users/{uid}` (`documents:batchGet`) and a query that counts their areas (`:runQuery`) with that transaction, then `documents:commit` with the new area (precondition: it must not exist) and a write of `areasChangedAt` on the user's document. Because every create reads and writes the user's document, two creates at once for one user always conflict, whether or not Firestore locks a listed collection: one commit is refused with 409 ABORTED, and its retry sees the other's area. The reads are the POST forms because the Firestore emulator never answers a GET with `transaction` in its URL. A transaction refused for contention is tried at most 5 times in all, with a short random pause that grows, then the API answers 503. Over the limit, the transaction is rolled back.
- **Rename and delete use preconditions, not transactions:** `PATCH` with `updateMask.fieldPaths=name` and `currentDocument.exists=true`, and `DELETE` with `currentDocument.exists=true`; Firestore's 404 becomes the API's 404.
- **One shared REST client, `internal/firestorerest`:** the request helper (token, 5-second timeout, 1 MB answer cap, errors without the URL), `TokenSource`, `StaticToken`, `MetadataTokens`, `StatusError`, document ID checks and the transaction loop. The areas adapter `internal/areas/firestoreareas` uses it. The invite adapter `internal/auth/firestoreinvites` keeps its own copy for now: changes under `internal/auth/**` need Andy's review, so moving it is a follow-up.
- **Error codes:** 400 `invalid_request`, `invalid_name` or `invalid_point`; 409 `area_limit`; 422 `not_covered` (the forecast routes answer 404 for it, but a create of a valid request that can't be saved is 422); 404 `not_found`; 502 when the point can't be looked up; 503 `areas_unavailable` when Firestore can't be read or changed.

## Consequences

- A user can save up to 25 areas, and no burst of requests can save a 26th.
- Each create costs two document reads, a list of up to 25 documents and two writes; each list, one list read. For 10 users this is far inside Firestore's free tier.
- The API now writes to Firestore. At deploy (M8) its service account needs `roles/datastore.user`, not ADR-0066's read-only `roles/datastore.viewer`. That widens what a bug in the API could change, including the invite list (R-MEDI-96 in `docs/security/saved-areas.md`).
- Moving an area to a new point and sharing areas are not possible; a new route would add them.
- If a later store needs queries or more transactions, `internal/firestorerest` grows; switching to the Go client stays an adapter change behind the same ports.
