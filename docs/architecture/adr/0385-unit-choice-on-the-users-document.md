---
title: Each account's choice of inches or metric is a field on its users document, returned by GET /me
status: proposed
date: 2027-01-01
---

# ADR-0385: Each account's choice of inches or metric is a field on its users document, returned by GET /me

## Context

Medi writes every number in inches, feet, °F and mph. People will be able to read it in metric instead (MEDI-897). The choice has to follow the account to every device and, later, to the daily email, which has no browser to ask. So Medi has to store a setting for the whole account. It has none today: alert choices belong to one saved area ([ADR-0250](0250-alert-choices-on-the-area.md)).

Each account already has a Firestore document, `users/{uid}`. It holds `areasChangedAt` and `devicesChangedAt`, which make two saves at once conflict ([ADR-0067](0067-saved-areas-in-firestore.md), [ADR-0251](0251-web-push-notifications.md)).

## Decision

- **The choice is the field `units` on `users/{uid}`**, `imperial` or `metric`. Every read and write of it names only that field, as the other writers of the document do with theirs. A later account-wide setting, such as default models, gets its own field beside it.
- **One function decides the units**, `units.Decide`: the saved choice; else metric when the account has saved areas and all are in Canada; else inches. A point's time zone says whether it is in Canada, as elsewhere in the API. What the function works out is not saved, so it follows the areas until the person chooses.
- **`PUT /me/units` writes the choice. `GET /me` returns the units**, so a page that already asks who is signed in needs no second request.
- **Sign-in never depends on the units.** When the choice or the areas can't be read, or both together take over 2 seconds, `GET /me` answers 200 with inches and the API logs why. Medi doesn't fall back to the areas when only the choice can't be read: that could show metric to someone who chose inches.
- **The web passes the units into its formatter** on each call. They are never kept in a variable of the server's, where two people's requests would mix.

## Consequences

- `GET /me` now waits for Firestore: one document, and for an account with no choice also its saved areas, at most 25 documents. A slow database can add up to 2 seconds to it. Before, it waited for Firestore only when the invite check had nothing remembered.
- An account with no choice can change units by itself, when it saves its first US area or deletes its last one.
- A stored value that is neither word counts as unreadable: inches, and a line in the log, until the person chooses again.

## Options not taken

- **A cookie or the browser's storage.** It would not follow the account to another device, and the email could not read it.
- **A new collection of settings.** One more document to read for each request, and no gain over a field on the document each account already has.
- **A `GET /me/units` route.** Every page that needs the units already asks `GET /me`.
- **Save the worked-out units when an account is made.** An account has no areas then, so everyone would start in inches.
