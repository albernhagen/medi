---
title: In prod a job of its own checks for alerts every 30 minutes, and the digest stops doing it
status: proposed; its email after failed runs only extended by ADR-0358 (also after 2 hours with no successful run)
date: 2026-12-31
---

# ADR-0337: In prod a job of its own checks for alerts every 30 minutes, and the digest stops doing it

## Context

The alert check tells people about avalanche danger, warnings and new forecasts ([ADR-0323](0323-avalanche-alerts.md)). In prod only the digest, the daily email job, ran it, from 05:30 to 07:30 Colorado time. Colorado's center publishes at about 16:30, so its forecast was told the next morning. The `alerts` command already runs the check by itself, and two checks at once send each alert once, because each is claimed in Firestore first.

## Decision

- **A Cloud Run job, `medi-alerts`,** runs `/app/alerts` from the API's image: one task, no retry, stopped after 4 minutes 45 seconds. The command stops itself after 4 minutes and then finishes the send it has claimed.
- **At 10 and 40 minutes past every hour, day and night.** Not on the hour: the phone's morning summary takes its snow from forecasts that the digest saves, and the digest's runs start at 00, 15, 30 and 45. A check at the same minute could send the summary before the snow is there.
- **An account of its own, `medi-alerts`:** read and write Firestore, read sign-in accounts, the Resend key and the phone notification key. Andy decided on 2026-12-30 that it may read that second key from Secret Manager.
- **The digest stops checking in prod, the phone summary included.** The summary needs only the time of the digest's cutoff, which the `alerts` command has too (07:30). `MEDI_DIGEST_ALERTS=off` in the digest's settings turns the step off. Terraform writes that line in the same apply that makes the job, so alerts don't stop while the apply waits for approval. On the local stack nothing sets it, and the digest goes on checking there.
- **A deploy updates this job before the digest job,** and only warns when it can't.
- **An email to the owner after 3 failed runs in a row.** One failure needs nothing, since the next run tries the same alerts. The rule counts 3 failures in 80 minutes: those hold at most 3 runs.
- **The schedule and the email rule start with `digest_schedule_enabled`,** because the check needs the same sender and Resend key.

## Consequences

- An alert arrives within about 35 minutes of its cause: 30 between runs and at most 4 for a run. What holds at 06:00 arrives at 06:10. Someone whose areas are all in Alaska or Hawaii now gets a morning summary too, once it is 06:00 there.
- **Cost: about $0.16 a month.** $0.10 for the seventh Cloud Scheduler job (3 are free) and $0.06 for one more secret version, the job's settings. Computing time fits the free tier: 1,488 runs in a 31-day month, at Cloud Run's minimum of 1 minute, use 89,280 of the 240,000 free vCPU-seconds and 44,640 of the 450,000 free GiB-seconds. The other jobs need roughly 75,000 vCPU-seconds. If every run took its full 4 minutes, this job would use 357,120 vCPU-seconds and cost about $3 to $4 more. From September 2027 Google can charge about $0.35 a month for the email rule. These are Google's list prices as known when this was written; the build had no access to Google's price page.
- The check reads an area's avalanche forecast at most 30 times a day: none in its quiet hours.
- If the deploy after the apply updates the digest but not this job, nothing checks for alerts. The job then still has the empty image it was made with, its runs fail, and the email follows.
- No email comes when the job isn't started at all, for example while its schedule is paused.
- The digest's account can still read the phone notification key. Taking that away in the same apply would make digest runs fail until the next deploy, because the running job's settings still name the key. A later change removes it.

## Options not taken

- **Delete the check from the digest.** Less code, but no alerts from the merge until the apply is approved and shipped, and none on the local stack without a second scheduler there.
- **More digest runs.** Each would repeat the digest's own work, and its account holds the Claude key.
- **An email when no run has succeeded for a while.** It would also catch a job that never starts, but it also fires when the spending stop pauses the schedules.
