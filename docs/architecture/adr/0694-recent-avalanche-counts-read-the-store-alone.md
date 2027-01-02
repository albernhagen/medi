---
title: The Areas page and the email count recent avalanches from the store alone, and say nothing after 24 hours without a collection
status: proposed
date: 2027-01-02
---

# ADR-0694: The Areas page and the email count recent avalanches from the store alone, and say nothing after 24 hours without a collection

Extends [ADR-0287](0287-stored-avalanche-reports.md), whose reads collect from a source when the last collection is more than 30 minutes old. Ticket MEDI-694.

## Context

The Areas table and the daily email say how many avalanches were reported near each saved area in the last 7 days. The ticket asks for no outside request from either. A glance and an email are the same for every account, while CAIC's records are for its readers only. Neither place says that a count is out of date.

## Decision

- **A read of the store alone.** `Service.Recent` asks no source and starts no collection, however old the last one is.
- **No CAIC, for anyone.** It takes no `Access`, so no caller can ask for restricted records.
- **Nothing after 24 hours.** A source counts only when its last successful collection is at most 24 hours old, the limit `GET /avalanche/reports` already has. With no such source the answer is "nobody can say", never a count: the table says "Didn't load", the email has no line, and reports don't keep the area out of "Quiet today".

## Consequences

- A count can be up to 24 hours behind.
- The count depends on other reads to collect Avalanche Canada's reports. These do, from any account: the Avalanche view of any point's forecast page, the avalanches on a map, Claude's `list_nearby_avalanches`, and the AI summary of a Canadian point, on its Overview or in the daily email. A US point's Overview does not: its summary reads no public reports.
- After a day with none of these, the table says "Didn't load" until one happens. An account with only US areas can see that routinely, even when it opens every Overview each day. We accept that: an old 0 would read as a quiet week, and opening any area's Avalanche view brings the count back.

## Options not taken

- **Collect on this read too:** an outside request from the Areas page and the email, which the ticket rules out.
- **Answer from data of any age and show "as of" a date:** more text in a narrow column and in the email, and an old 0 can still read as a quiet week.
