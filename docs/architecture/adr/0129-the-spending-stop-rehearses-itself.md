---
title: The spending stop rehearses itself with every budget message
status: proposed
date: 2026-12-29
---

# ADR-0129: The spending stop rehearses itself with every budget message

## Context

The spending stop ([ADR-0111](0111-alerts-backups-rollback-and-a-spending-stop.md)) runs for real only when a month's bill reaches $20. If it were broken, nobody would know until then. The runbook asked Andy to send a test message by hand, and Andy doesn't want to.

## Decision

- **Google's own messages are the test.** It sends the budget's status several times a day, whatever the bill. Under the limit, the workflow now asks Cloud Run to validate a change of the site's scaling, as the account that would stop it. `validateOnly` saves nothing.
- **An email when a run fails, or when none has succeeded for 23 hours.**
- **`terraform-apply.yml` shows the last runs' results.** It never holds back an apply.

## Rejected

- **A test that really stops the site:** it takes the live site down.
- **A scheduled job that sends test messages:** one more thing to run, and it would skip the part between Google's billing and the topic.

## Consequences

- The rehearsal doesn't cover pausing the digest schedules, or the switch to zero instances itself.
- It asks for the normal scaling, not for zero. So even if `validateOnly` were ignored, the site would stay up.
- From September 2027 at the earliest, alerts cost money; this one reads a sixth metric, about $0.35 a month.
