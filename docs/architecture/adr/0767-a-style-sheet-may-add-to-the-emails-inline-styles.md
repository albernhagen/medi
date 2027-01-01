---
title: A style sheet in the daily email may only add to its inline styles
status: proposed
date: 2027-01-01
---

# ADR-0767: A style sheet in the daily email may only add to its inline styles

Replaces one rule of [ADR-0094](0094-digest-html-with-forecasts-and-stored-summaries.md): that styles are inline only. The rest of that ADR stands. Ticket MEDI-767.

## Context

ADR-0094 put every style inline, because many email clients drop style sheets. MEDI-767 added wind and 14-day snow to the areas table. The table must read on a 360 px phone without sideways scrolling, also where the mail app drops media queries, and should keep columns on a wide screen. Inline styles can't change with the screen's width.

## Decision

- **Inline styles alone give a complete, readable email.** Nothing a reader needs may depend on a style sheet, and nothing may scroll sideways without it.
- **A style sheet in the head may add to it.** Today that is one media query that turns the areas table's stacked blocks into columns from 480 px, and shows the column headings and the likely snow ranges.
- **Both forms are tested.** `apps/web/e2e/daily-email.spec.ts` draws the saved emails with the style sheet and without it.

## Options not taken

- Inline styles only, with columns at every width: the table doesn't fit a phone.
- Inline styles only, stacked at every width: a wide screen loses the columns the ticket asks for.
- Fluid cells that wrap with no media query: the cells don't line up under headings.

## Consequences

- A mail app that drops the style sheet or the media query shows the stacked form at any width, without the likely ranges.
- The style sheet needs `!important` to override the inline styles.
