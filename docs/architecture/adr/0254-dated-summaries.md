---
title: Keep one copy of the AI summary per share key and local date, for good
status: proposed
date: 2026-12-31
---

# ADR-0254: Keep one copy of the AI summary per share key and local date, for good

This adds to [ADR-0084](0084-shared-summaries-by-share-key.md) (one stored summary per share key, the ID of a forecast point, time zone and avalanche zone). For the copies only, it replaces the rule in [ADR-0117](0117-avoid-list-in-code-and-fewer-summary-calls.md) that the avoid list is never stored.

## Context

Area history (epic MEDI-673) will let a person open a past day. The AI summary is one document per share key, and each new summary replaces it. Yesterday's is gone.

## Decision

- **A second collection, `summaryDays/{shareKey}_{YYYY-MM-DD}`.** After a new summary is stored as the latest, the service writes a copy under its date. A later summary on that date replaces that copy only. `summaries/{shareKey}` keeps its shape, so nothing that reads it changes.
- **The same port.** `summary.Store` gets `GetDated` and `PutDated`. The in-memory store and the Firestore adapter pass the same contract tests.
- **The date is the first day of the summary's input,** which is already in the area's time zone. A summary made at 23:30 in Denver is kept under the Denver date. One whose sources were read just before midnight keeps the day it describes.
- **The copy holds** the summary, watch and gap notes, the ride suggestions, the avoid list, `inputHash` and `madeAt`. It does not hold the inputs. Colorado's regional discussion is never an input ([ADR-0074](0074-summary-input-bundle.md)), so it can't be in the copy.
- **The avoid list is kept in the copy.** ADR-0117 builds it from the center's forecast each time a summary is shown, so that it is always the latest. Medi doesn't keep past forecasts, so for a past day it could not be built again, and the ride suggestions would stand alone. The copy keeps the list as it was shown when the summary was made.
- **A failed copy costs no call.** The latest summary is written first. If the copy is refused, the service returns the new summary with `ErrDatedNotStored`, and the API logs it. The next request reuses the stored summary. The copy is not tried again, so that date keeps its earlier copy or has none.
- **Copies never expire,** and `firestore.rules` already deny every client every path.

## Consequences

- One more Firestore write for each new summary: at most 40 a day, the daily cap on Claude calls. That is at most about 15,000 documents a year of a few kilobytes each.
- No extra Claude call. A date with no new summary for a share key, because nobody opened the area or the call failed, has no copy.
- History starts the day this ships.
- A copy is not checked against current ratings. Whoever shows one must show its date and must never present it as today's.
- When the share key's prefix changes, as in ADR-0117, older copies are under the old keys.

## Alternatives considered

- **A subcollection, `summaries/{shareKey}/days/{date}`.** It works too, but every other per-day record in Medi is a flat collection with the date in the ID.
- **Leaving the avoid list out,** as the latest summary does. The list for a past day would be lost for good.
- **Writing both documents in one commit.** A problem with the copy would then also lose the latest summary, and the next request would pay for another call.
