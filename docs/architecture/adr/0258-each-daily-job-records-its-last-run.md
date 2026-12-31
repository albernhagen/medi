---
title: Each daily job records its last run in Firestore for the Admin page
status: proposed
date: 2026-12-31
---

# ADR-0258: Each daily job records its last run in Firestore for the Admin page

## Context

The owner wants the Admin page to say whether the morning email, the forecast check and the Chris Tomer video job worked, and how much of each daily cap is used (MEDI-609). The counts for the caps are already in Firestore. What a job writes today doesn't say how it ended: `digestSent` has a document per person that is claimed before the send, `forecastRecords` holds only the points that worked, and `videoTranscripts` changes only when there is a new video.

## Decision

- **One new collection, `jobRuns/{job}`,** with one document per job: `finishedAt` and `worked`. Each run replaces it as the last thing it does. There is no history and no error text.
- **The record never changes the job.** The write has 5 seconds of its own, also when the run was stopped or ran out of time. A failure is one warning in the log, and the exit code stays the same.
- **`worked` follows the exit code,** except that a video run that finds the day's Gemini requests used up is recorded as failed. It exits 0 so that it sends no second alert, but the newest video is still missing.
- **One route, `GET /admin/status`, for the owner only.** It reads the three job documents and the day's count document of four caps. It uses plain reads outside a transaction, so it can't take from a cap or hold up a job that counts.
- **A cap is reached when one more use no longer fits.** Open-Meteo calls are weighted, and a forecast takes 8, so its count stops a little under the cap.

**One in, one out:** nothing is removed. No page shows this today, the alert emails stay because they reach the owner without a visit, and no existing document says how a job ended.

## Consequences

- At most about 20 more Firestore writes a day (the digest runs 9 times, the video job 10, the forecast check once), and 7 reads each time the owner opens the Admin page.
- A run that can't start, or is killed outright, leaves no record. The page then shows the run before it until 26 hours have passed, and the alert email covers the gap.
- A new daily job must be added to the list in the API and in the web app.

## Alternatives considered

- **Asking the Cloud Run and Cloud Logging APIs.** They know about killed runs too, but the API would need a new permission, and local development has neither.
- **Working it out from the documents that exist.** None says that a run failed, and a quiet day looks the same as a broken job.
- **A document per run.** History the page doesn't show, and documents that would need deleting.
