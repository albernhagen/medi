---
title: The owner is also emailed when the alert check has not succeeded for 2 hours
status: proposed
date: 2027-01-01
---

# ADR-0358: The owner is also emailed when the alert check has not succeeded for 2 hours

## Context

[ADR-0337](0337-alert-check-every-30-minutes.md) emails the owner only after 3 failed runs of `medi-alerts`, the job that looks for avalanche alerts every 30 minutes. A job that never starts, for example because its schedule is paused, fails no run, so nobody is told. ADR-0337 left the second email out because the spending stop, which pauses every schedule at the monthly limit, would set it off too.

## Decision

The same alert rule gets a second condition: no successful run for 2 hours. The extra email while the spending stop holds the site is accepted, and the rule's text and the [runbook](../../runbooks/alerts.md#avalanche-alerts) say so.

## Consequences

- A check that silently stops is noticed in about 2 hours, after 3 or 4 missed runs.
- Runs that keep failing can bring two emails: one after 3 failures, one after 2 hours.
- Google counts a gap only after a data point written since the rule was made or last changed. A job that has not succeeded since then sends no email of this kind.
- No new resource: it is one more condition on an existing rule. From September 2027 Google can charge for alerts, and this condition may add to that. The build could not check the price.

## Options not taken

- **A rule of its own.** It would be a second rule to keep up for the same problem.
- **Keep quiet during the spending stop.** The rule cannot see whether a schedule is paused.
