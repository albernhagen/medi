---
title: The daily digest links to Medi for full forecast text
status: accepted
date: 2026-12-30
---

# ADR-0191: The daily digest links to Medi for full forecast text

Supersedes the 2025-12-25 decision (MEDI-8) to keep full forecast text in the email, and the digest parts of [ADR-0102](0102-caic-discussion-in-the-owners-daily-digest.md) and [ADR-0144](0144-caic-regional-discussion-for-named-accounts.md): no email quotes CAIC's Regional Discussion now. The forecast page's part of ADR-0144 stays.

## Context

Andy (2026-12-30): "We will have to pare down the email to have more focused daily content", and on the choice of what to do with the "Full forecasts" section: "Cut it, link to Medi instead". The section held each area's full avalanche forecast, the NWS discussion, Environment Canada's town forecast and alert text, and CAIC's Regional Discussion for the named accounts. It made the email long, and to stay under Gmail's 102 KB clip it shrank in eight steps.

## Decision

- The email keeps the overview table as it was and one short block per area: danger by elevation band, the bottom line cut at 400 characters (was 1,200), problems one line each, the AI summary, today's weather and the next 2 days, alert titles, and links.
- Each block links to the area's forecast page in Medi at its avalanche section (`#avalanche`) and its discussion section (`#discussion`, the town forecast and alerts for a Canadian area), plus the center's own page and the page itself. The site needs sign-in, so a signed-out reader signs in first.
- A quiet area gets no block, only its table row and its name in one line under the blocks: no warning or alert, danger 2 or lower in every band or no rating, and under 1 inch of snow at the top of the model range for the next 3 days. These numbers are starting values, not Andy's.
- The eight shrinking steps go. One rule replaces them: only when the HTML part would still reach 100 KB (many busy areas, each at its limits) do the blocks end early, and one line names the areas past the last block that fits. Every area keeps its table row.
- The digest stops reading CAIC's Regional Discussion: the port `digest.RegionalDiscussions`, the options `CAICReaders` and `Regional` and the adapter in `cmd/digest` go, so the job makes no call to CAIC's site. `MEDI_CAIC_OWNEREMAIL` now matters only to the API. The forecasts still carry the NWS discussion and the town forecast, because they come with the area's summary bundle that the API shares.

## Options not taken

- Keep the full text and only shorten the blocks: the email stays long, which is what Andy asked to change.
- Drop the AI summary or the problems to fit 25 busy areas: they answer "where is it dangerous today"; the table row already carries an area whose block doesn't fit.
- Keep shrinking steps for the blocks: harder to read and test than ending the blocks early, and a reader can't use 25 long blocks anyway.

## Consequences

- An email with 25 busy areas, each at its limits, is under 100 KB with 15 or 16 blocks. A typical email has a few blocks and is a phone screen or two.
- Reading the full text takes a tap and, when signed out, a sign-in. The sign-in flow may drop the `#avalanche` or `#discussion` part of the link; that is web-app work outside this decision.
- The digest still carries text it no longer shows: the NWS discussion and town forecast come with the area's summary bundle, at no call of the digest's own. It uses them only to choose the discussion link's words and notes.
