---
title: A per-account switch for the full Medi logo, with the artwork uploaded by the owner and kept in Firestore
status: withdrawn 2026-12-30; the feature was removed the day it merged
date: 2026-12-30
---

# ADR-0162: A per-account switch for the full Medi logo, with the artwork uploaded by the owner and kept in Firestore

> Withdrawn on 2026-12-30: Andy decided the one logo everyone sees is enough. The switch, the upload, `/settings` and the routes below are gone from the code. Nothing reads or writes `users/{uid}.fullLogo` or `branding/fullLogo` any more.

## Context

Everyone sees the clean Medi logo (`apps/web/app/brand/`). Andy wants each account to be able to switch to the full version instead (MEDI-392). The full artwork is private: it must never enter this public repo. Andy decided on 2026-12-30 that he uploads it once on a page only the owner sees, and Medi keeps it in its database.

This adds a per-user setting, a new kind of stored data (an uploaded file) and a route that serves that file, so it changes the data model and a trust boundary.

## Decision

- **The switch is a field on the user's document.** `users/{uid}` gets a boolean `fullLogo`, next to the `areasChangedAt` field saved areas already keep there. Reads and writes name only that field. A user without it is off, so a new account is off. It is read through the API, so it follows the account to every device.
- **The artwork is one Firestore document.** `branding/fullLogo` holds `contentType` and `data` (bytes). It is at most 256 KiB, so in base64 it fits Firestore's 1 MiB document and the API's 1 MiB read. No Cloud Storage bucket, no new infra or IAM: the API's service account already reads and writes Firestore, and `firestore.rules` deny every client.
- **Only the owner uploads.** `PUT /logo/full` sits behind the sign-in check and the owner check `MEDI_OWNEREMAIL` drives (ADR-0149): anyone else gets 403 `not_owner`. With the setting empty, nobody can upload. The body is JSON with the file in base64, capped before it is read.
- **The type comes from the bytes.** A PNG starts with the PNG signature; an SVG is UTF-8 whose first element is `<svg`. Anything else is 400 `not_image`; over the cap is 400 `too_large`. A refused upload writes nothing, and an accepted one replaces the file in one write.
- **The artwork goes only to an account whose switch is on.** `GET /logo/full` answers 403 `full_logo_off` otherwise, and 404 `no_full_logo` with nothing uploaded. It sends `X-Content-Type-Options: nosniff` and `Content-Security-Policy: default-src 'none'; style-src 'unsafe-inline'; sandbox`. The web server passes it on at `/brand/full-logo` with the same headers, and the top bar shows it only through an `img` element, where an SVG can't run script. It is never inlined.
- **The switch is hidden until there is artwork.** `GET /me/logo` returns the switch and whether the artwork is uploaded. Without it, `/settings` shows no switch and the top bar keeps the clean logo.
- **Signed out, always the clean logo.** The layout asks only with a session cookie, and streams the answer in, so a page never waits for it. The sign-in page's plate is never swapped.

## Consequences

- One more Firestore read pair (the user's field, then whether the artwork exists) on every signed-in page, and, with the switch on, two more for the artwork (the switch again, then the file). The account's own browser keeps the artwork for five minutes (`private, max-age=300`, `vary: cookie`), so it is read at most about 12 times an hour per browser, not on every page; a replaced file can take five minutes to show. The volume is capped by the API's per-user rate limit (ADR-0093), which counts every one of these calls. Medi is invite only, so 100 page views in a day by one person is about 200 small reads, against Firestore's 50,000 free reads a day.
- Whoever takes over the owner's Google account can replace the artwork that switched-on accounts see. The file still only ever shows as an image.
- Turning the switch off doesn't delete anything; the artwork stays until the owner replaces it. There is no delete route.
- Tests use plain placeholder images; the real artwork exists only in prod's database.
