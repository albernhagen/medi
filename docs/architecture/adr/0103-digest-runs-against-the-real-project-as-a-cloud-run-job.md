---
title: The digest command runs against the real project as a Cloud Run job, with the project alone picking emulators or Google
status: proposed
date: 2026-12-27
---

# ADR-0103: The digest command runs against the real project as a Cloud Run job, with the project alone picking emulators or Google

## Context

The digest command (ADR-0081) ran only against the local emulators and Mailpit, so friends got the morning email only when Andy ran it from a laptop. MEDI-204 lets it run in prod from a Cloud Run job that starts it every 15 minutes from 05:30 to 07:30 America/Denver: 9 runs a morning. The job, schedule and service account are Terraform written by hand in a separate change. Three things the local version could ignore matter in prod:

- It needs credentials for Firestore and Firebase Auth, and a real mailer (Resend, ADR-0088).
- A local setting left in the job (an emulator host) or a Resend key in a local run must never mix real and fake.
- ADR-0094 gave each run its own in-memory cap of 1,500 weighted Open-Meteo calls, assuming one run a day. With 9 runs a morning the digest could spend 13,500, and with the API's 8,000 pass Open-Meteo's free 10,000.

## Decision

- **One image, two entry points.** `apps/api/Dockerfile` already builds `/app/digest` next to `/app/api`; the job overrides the entrypoint with `/app/digest -project <id>`. The API's entrypoint stays `/app/api`.
- **The project picks the mode, and nothing else can.** A `demo-` project uses the emulators and Mailpit, needs both emulator settings and refuses `MEDI_RESEND_APIKEY`. Any other project (which must look like a Google Cloud project ID) uses Google and Resend, and refuses `FIRESTORE_EMULATOR_HOST`, `FIREBASE_AUTH_EMULATOR_HOST`, `-smtp` and `-from`. No flag picks the mailer. `internal/digest/authaccounts` checks the same rule on its own.
- **Credentials from the metadata server.** For a real project one `firestorerest.MetadataTokens` gives the runtime service account's token to every Google call: Firestore (as the API does) and Identity Toolkit's `accounts:lookup`, which `authaccounts` now calls at `https://identitytoolkit.googleapis.com` with that token. There is no key file.
- **Settings from the environment**, names fixed because the Terraform sets them: `MEDI_AUTH_PROJECTID` (must equal `-project`), `MEDI_RESEND_APIKEY`, `MEDI_DIGEST_FROM`, `MEDI_PUBLIC_URL` (https, an origin with no path, so every link starts with it), `MEDI_APP_USERAGENT`, and `MEDI_CAIC_OWNEREMAIL` as the API reads it. `MEDI_ANTHROPIC_APIKEY` may be set but is not used: the digest reads stored summaries only (ADR-0094). A missing or bad setting sends nothing, exits 2 and names the setting, never its value.
- **In process, never through the API.** The command calls the weather, avalanche and summary packages itself, so the job's account needs no invoker role on the API. There is no API route that starts a digest.
- **A failing provider can't spend the day's sends.** `digest.Options.MaxFailedSends` stops a run after that many failed sends in a row; the command sets 3 with Resend and none with Mailpit. `digest.ErrAlreadySent` is not a failure, and the sent record (ADR-0090) is checked before the mailer.
- **Time limit below the job's.** The run stops itself after 9 minutes, under the job's 10. The people it had not reached, by time or by the failure stop, count as failed, so the printed totals add up to the invited count.
- **A daily Open-Meteo total for all digest runs.** This corrects ADR-0094's one-run wording. `openmeteo.DailyBudget` gains an optional `SharedTotal` port: every call it allows is also spent from the shared total, with the same limit, and refused when the total is used up or can't be read or written (fail closed). `internal/digest/firestoreopenmeteo` implements it as `digestOpenMeteoCalls/{YYYY-MM-DD}` (UTC) with an integer `count`, through `firestoresends`' transaction, which gains `NewIn` (another collection) and `Add` (more than one at a time). `firestore.rules` already deny every client. The digest's 1,500 is now a day's total, so with the API's 8,000 the two stay under 10,000. The API's budget is unchanged and stays in memory.

## Consequences

- Friends get the digest without Andy's laptop once the hand-written Terraform and runbook steps are applied; the first real test digest is Andy's step.
- Each digest Open-Meteo call costs one Firestore transaction (about 0.1 s). A run makes a few hundred at most, so this fits in the 9 minutes. Calls in one run wait for each other at the budget.
- A Firestore outage stops the digest's Open-Meteo calls; those areas go out with one sentence saying their forecast could not be read, as for any other source failure.
- The job's service account can read every Auth account's email (R-MEDI-170-2); Terraform keeps that grant off the API's account.
