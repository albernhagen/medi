---
title: The benchmark recording runs once a day as its own Cloud Run job
status: proposed
date: 2026-12-31
---

# ADR-0279: The benchmark recording runs once a day as its own Cloud Run job

## Context

The `benchmark` command keeps what every model and ensemble forecast for four fixed places ([ADR-0237](0237-benchmark-site-forecasts.md)). A day it doesn't run can't be recorded later, and nothing runs it in prod. The other jobs are Cloud Run jobs that Cloud Scheduler starts and each deploy updates ([ADR-0103](0103-digest-runs-against-the-real-project-as-a-cloud-run-job.md), [ADR-0110](0110-deploy-from-github-actions-and-terraform-never-picks-the-image.md)).

## Decision

- **A Cloud Run job, `medi-benchmark`,** runs `/app/benchmark` from the API's image: one task, each try stopped after 6 minutes.
- **At 08:20 Denver time.** The digest's last run starts at 07:30 and ends by 07:40, so the two don't meet Open-Meteo's limit per minute together. The forecast check at 07:50 calls nothing.
- **One retry of a failed run, none by the scheduler.** The digest and the video job need no retry because they start again soon; this one starts once a day. A retry fetches only what is missing and counts toward the same 450 calls, so it can't pass the cap.
- **An account of its own, `medi-benchmark`,** whose only project role is `roles/datastore.user`. It gets no app secret.
- **`deploy-job.sh` updates it,** as it does the other jobs. If that fails, the deploy only warns.

## Consequences

- No email follows a failed run yet. ADR-0237 asks for one; MEDI-368 limits this change to the job, its schedule, account, grants and settings. Until a later ticket adds the alert, someone has to look (R-MEDI-368 in [benchmark-sites.md](../../security/benchmark-sites.md)).
- A sixth Cloud Scheduler job, at $0.10 a month past the 3 that are free. The run itself fits Cloud Run's free tier.
- A sixth runtime-settings secret, which only the deploy and Terraform accounts read. It replaces nothing: each job has its own.

## Alternatives considered

- **A step in the digest or the forecast check.** A failure would be hidden in another job's result, and the forecast check must never call Open-Meteo (ADR-0167).
- **A deploy script of its own.** `deploy-job.sh` already takes the job's name.
