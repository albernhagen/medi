---
title: Avalanche Canada public reports stream with "Recent reports nearby", not in their own section
status: proposed
date: 2027-01-01
---

# ADR-0361: Avalanche Canada public reports stream with "Recent reports nearby", not in their own section

## Context

[ADR-0065](0065-avalanche-canada-public-reports.md) gave the public reports of Avalanche Canada's Mountain Information Network their own section on the area page, streamed apart so that they never held up the forecast. The "Recent reports nearby" block now lists field reports from every source, including these (MEDI-764). Keeping the section would show them twice.

The activity route (`GET /avalanche/activity`) lists these reports without their activities, their avalanches' details or any sign of instability but cracking and collapsing. `GET /avalanche/reports` has all of those.

## Decision

- The section is removed. The block's "Field reports" list shows each public report once, adding what `GET /avalanche/reports` says of it.
- The block streams once the activity, avalanche forecast and public reports calls have all answered.
- When the activity call fails, the block lists the public reports alone and credits the network with a link.

This replaces ADR-0065's own section on the page. `GET /avalanche/reports` stays its own signed-in route, and the rest of the page still streams without waiting for it.

## Consequences

- A slow public reports call also holds back the avalanche sentence, rose and match line, for at most its 15-second timeout.
- On a Canadian point the block makes no new request: the page already asked for both answers.

## Options not taken

- **Stream the block first and add the details later:** reports would change under the reader, and it needs a second loading state inside the list.
- **Have the activity route return every field:** an API change, outside MEDI-764.
