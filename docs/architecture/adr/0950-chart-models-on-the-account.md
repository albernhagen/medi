---
title: The models switched off on the charts are one field on the user's own document
status: proposed
date: 2027-01-01
---

# ADR-0950: The models switched off on the charts are one field on the user's own document

## Context

Each person can switch weather models on and off on the forecast charts. The choice was kept in the browser, so it did not follow them to another device (MEDI-428). Medi had no place for a setting that belongs to an account and not to a saved area.

## Decision

- **The choice is the field `hiddenModels`**, an array of model ids, on the user's Firestore document `users/{uid}`. Saved areas and devices keep a field each there too ([ADR-0067](0067-saved-areas-in-firestore.md), [ADR-0251](0251-web-push-notifications.md)). A save names only this field, so it can't change theirs.
- **It holds the models that are off.** A model Medi adds later is in nobody's list, so everyone sees it.
- **No field and an empty list mean different things.** No field: this account never chose, so the browser's own choice shows. An empty list: this person chose every model, and it wins over the browser's.
- **The last save wins.** A save is one write that reads nothing first.
- **`GET` and `PUT /chart-models` read and replace the list.** An id Medi doesn't know is kept, because the forecast doesn't return every model for every point.
- **The web server reads the choice before it draws the charts**, at the same time as the forecast, and waits at most 5 seconds. So a hidden line never shows first.
- **The browser still keeps a copy.** It is used when the account has no choice or can't be read.
- **A tab keeps its last choice over older answers.** The web server notes when it asked for the choice and when it stored a save, both on its own clock. An answer asked for before the save ended may not hold it, so the tab's choice shows instead.
- **A tab's choices belong to one account.** Each answer carries a hash of the account's user ID. When it changes, the tab forgets its choices and drops a save it has not sent.

## Consequences

- Charts makes one more API request and one more Firestore read each time it opens. Each change is one write.
- A choice that could not be saved lasts on the open page. When the page is loaded again and the account has an older choice, the older one shows. The page says the choice was not saved.
- On a browser two people share, someone with no saved choice starts from the last one made there.
- A second setting for an account can be another field on the same document, with its own route.

## Options not taken

- **A document of its own for settings.** It would hold one field today, and a general settings store is not needed yet.
- **Store the models that are on.** Every new model would be hidden for everyone who had ever chosen.
- **Let the browser's copy win when it is newer.** It needs times from two clocks, and the hidden lines would show until the browser had read its copy.
- **A cookie.** The server could draw from it, but it would not follow the person to another device.
