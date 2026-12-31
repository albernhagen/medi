---
title: The invite list keeps the day each person last used Medi
status: proposed
date: 2026-12-31
---

# ADR-0229: The invite list keeps the day each person last used Medi

## Context

The owner's Admin page lists who may sign in, but not whether they ever did (MEDI-608). A sign-in time would mislead: a session lasts 30 days after last use ([ADR-0223](0223-session-renewal-with-a-refresh-cookie.md)). This is the first record Medi keeps of a person using it, so it should hold as little as answers the question.

## Decision

- **One field, `lastUsedOn`, on the person's document in `invites`:** the UTC day of their last signed-in request. No time, address, page or history. Removing the person deletes it.
- **An empty `lastUsedOn` means "not used yet"; no field means "no record".** Every new invite is written with it empty. Invites from before this change have no field, so the page doesn't claim those people never used Medi.
- **The API writes it from the invite lookup** it already does at most once a minute per person and instance, and only when the stored day is older than today.
- **Nobody waits for the write.** It runs beside the request, for 5 seconds at most. A failure is logged without the person, and the next lookup tries again.
- **The write needs an existing document.** Firestore refuses it for someone removed a moment before, so it can't put them back on the list.
- **Adding someone already on the list changes nothing.** It used to replace the document, which would now lose the day.

## Alternatives

- **Comparing `addedAt` with the date this shipped:** needs that date in the code, and is wrong for anyone invited by an older API or command after it.
- **Writing in the request, before it answers:** certain to finish, but it slows the first request of the day, or fails it when Firestore does.
- **A collection of its own:** removing a person would then need two deletes, and one could be missed.
- **Firebase Auth's last sign-in time:** needs no write, but says when they signed in, not when they last used Medi.

## Consequences

- The day can be missed. Cloud Run gives the API no processor time between requests, so a write started by a person's only request of the day may not finish. Opening a page makes several requests, so this should be rare.
- Someone whose last request falls in the first minute after midnight UTC can show the day before, because the earlier lookup is still remembered.
- About one Firestore write a day for each person who uses Medi.
- An older `invite` command still writes invites without the field; those people show "no record" until they use Medi.
