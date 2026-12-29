---
title: "Medi watches itself: alerts, daily backups, rollback after a deploy and a spending stop"
status: proposed
date: 2026-12-29
---

# ADR-0111: Medi watches itself: alerts, daily backups, rollback after a deploy and a spending stop

## Context

Medi is live and deploys itself ([ADR-0110](0110-deploy-from-github-actions-and-terraform-never-picks-the-image.md)). Until now nobody heard about a failure until someone opened the site, the database had no backup, and the $10 budget only sent emails. On 2026-12-29 Andy asked for Medi to run with as little of Andy's time as possible, and approved a plan with a spending stop at $20.

## Decision

- **Three kinds of alert, by email:** the public address stops answering, more than 5 server errors in 5 minutes from either service, and a morning email run that failed or didn't happen. Each names its section in the [runbook](../../runbooks/alerts.md).
- **One database backup a day, kept 7 days.**
- **Every deploy is watched for 10 minutes.** At least 5 server errors that are also a fifth of a new revision's requests send both services and the digest job back to the previous release. So does a deploy that ships the API but not the web app.
- **At $20 in a month the site goes offline** and the digest schedules pause, through the budget's own notifications and a small workflow. It is andy-intelligence's design, and it never unlinks billing, which can delete data.

## Rejected

- **Alerts on every single error:** the forecast sources fail for a moment most days, and an alert nobody reads is no alert. The morning email is the exception: a run fails only when someone's email didn't go out. Failures in one morning make one alert.
- **Rolling back on the alerts themselves:** an outage at a forecast source would undo a good release.
- **Point-in-time recovery:** it costs more than daily backups, and a day of saved areas is little to lose.

## Consequences

- With about 10 users, a release that breaks a page nobody opens in those 10 minutes isn't caught. The alerts are the second net.
- A rolled-back commit is still on `main`, so it ships again with the next deploy unless someone reverts it.
- While the site is offline at the limit, deploys stop before shipping and say why. They never turn it back on.
- Google reports costs hours late, so a month can end somewhat above $20.
- Alerts are free until September 2027 at the earliest, then about $1.75 a month for the five metrics they read.
