---
title: The video job's keys reach production without a command
status: proposed
date: 2026-12-30
---

# ADR-0153: The video job's keys reach production without a command

## Context

The command that stores Chris Tomer's newest video transcript (MEDI-420) needs a Gemini key and a YouTube key in production. Andy wants no commands on a laptop. The app's other secrets were added from the clipboard with `gcloud`, so that no value passes through Terraform ([ADR-0110](0110-deploy-from-github-actions-and-terraform-never-picks-the-image.md)).

## Decision

- **A Cloud Run job, `medi-video-forecast`,** runs the API image's command hourly from 05:05 to 14:05 Denver time, as its own account with only its two keys and Firestore. It ships with each deploy, like the digest job.
- **The Gemini key is copied from GitHub.** Andy saves it as the Actions secret `GEMINI_API_KEY`. Each deploy adds it to Secret Manager when it changed.
- **Terraform makes the YouTube key,** limited to the YouTube Data API, and writes it to Secret Manager. So its value is also in the state.
- **A problem with this job never fails a deploy.** It warns instead.

## Rejected

- **The YouTube key by hand,** like the others: more steps for Andy, for a key that only reads public data for free.
- **The Gemini key through Terraform:** it would be in the state, and it spends money.
- **The digest's account and job:** the digest would then hold keys it doesn't need.

## Consequences

- `medi-deploy` can now read one app secret, the Gemini key. It gets that key from GitHub anyway.
- `medi-tf-check` can read the project's API keys, to compare the YouTube key.
- An alert follows 3 failed runs in 4 hours. One failure is normal and gets another try an hour later.
