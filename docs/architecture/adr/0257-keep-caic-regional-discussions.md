---
title: Keep one copy of CAIC's Regional Discussion per region and issue date, for good
status: proposed
date: 2026-12-31
---

# ADR-0257: Keep one copy of CAIC's Regional Discussion per region and issue date, for good

This adds to [ADR-0068](0068-caic-regional-discussion-for-one-account.md) (Medi reads the Colorado Avalanche Information Center's Regional Discussion) and [ADR-0144](0144-caic-regional-discussion-for-named-accounts.md) (only the accounts `MEDI_CAIC_OWNEREMAIL` names, at most 3, see it). When Medi asks CAIC, and who may read the text, stay as they are.

## Context

Area history (epic MEDI-673) will let a person open a past day. Medi keeps the discussion in memory only, and avalanche.org's archive did not carry this text when checked on 2026-12-30. A day not saved is lost. CAIC's terms prohibit automated reading. Andy accepted that risk for the named accounts, and chose on 2026-12-30 to start saving the text.

## Decision

- **A new collection, `regionalDiscussions/{regionId}_{YYYY-MM-DD}`.** The date is the day CAIC issued the discussion, in America/Denver. A copy holds the region id, date, title, issue time, expiry time, sanitised text and when Medi saved it. It never expires.
- **Saved only when the text is fetched anyway.** The request that gets a fresh answer from CAIC saves every region in it. An answer from memory saves nothing. There is no schedule and no extra request to CAIC, so a day on which no named account opens a Colorado point's Avalanche view has no copy. The page's other views never ask for the text ([ADR-0262](0262-area-page-as-five-views-of-one-address.md)).
- **The one issued last wins.** The save is one Firestore transaction. It reads when the stored copies were issued and leaves a newer one in place, also when two API instances overlap during a deploy. The same issue time replaces the copy, so a correction by CAIC is kept.
- **The save can't break the live answer.** It has 5 seconds in total, however many Firestore calls it makes. After that, or on an error, the API logs it without the text and answers as before.
- **The request waits for the save.** Cloud Run gives the API no CPU once a request is answered, so work left for later might not finish. Only the request that asked CAIC waits.
- **Bad items are left out.** A discussion with no issue time, no words, or a region id Firestore can't use as a document ID is skipped, and the others are saved. One answer saves at most 50 copies; CAIC has 3 regions.
- **One way to read.** `savedDiscussion` in `cmd/api` runs the live route's account check before it touches the store. No route calls it yet.
- **A new port, `avalanche.DiscussionStore`,** with one adapter, `internal/avalanche/firestorediscussions`.

## Consequences

- About 3 more documents a day of a few kilobytes each. The text is fetched at most 24 times a day, so the writes stay far inside Firestore's free tier.
- The page can take up to 5 seconds longer, at most once an hour, when Firestore is slow. The web server stops waiting for the discussion after 15 seconds.
- A failed save is not tried again until the next fetch, so that date may have no copy.
- Medi now holds CAIC's text for good, not for a day. Taking an account off the list also stops it reading saved copies. If CAIC objects, someone has to stop the saving and delete the collection by hand ([runbook](../../runbooks/delete-caic-discussions.md)).
- Nobody has checked that CAIC keeps a region's id the same from one issue to the next. Each copy also holds its date and title, and CAIC's title names the region, such as "Central Mountains". If an id changes, the History view can find the older copies by title and date.

## Alternatives considered

- **A daily job that fetches the text.** It would have no gaps, but it is a scheduled read of a site whose terms prohibit automated reading. It is out of scope for MEDI-677.
- **A plain overwrite, as the dated AI summaries do** ([ADR-0254](0254-dated-summaries.md)). It is one call fewer, but an older answer could replace a newer one.
- **Saving after the answer is sent.** The page would never wait, but on Cloud Run the save might not finish.
