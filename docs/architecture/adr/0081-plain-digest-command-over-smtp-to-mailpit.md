---
title: A Go command sends a plain digest per invited user through a Mailer port, to Mailpit only for now
status: proposed; its plain-text-only email, 64 KB body cap and 5-minute run timeout superseded by ADR-0094; its local-only, demo- project limit superseded by ADR-0103
date: 2026-12-27
---

# ADR-0081: A Go command sends a plain digest per invited user through a Mailer port, to Mailpit only for now

## Context

Medi's daily email is one of its two products (brief, goal 7). MEDI-170 builds the first working path: one email per invited user, listing their saved areas, with no forecast or summary yet. Mailpit already runs in compose as a local test inbox (ADR-0034).

Two stores have to be joined. The invite list is keyed by email (ADR-0066). Saved areas are keyed by the Firebase user ID (ADR-0067), and nothing in Firestore records a user's email. So the digest needs a third read to link an email to its user ID.

## Decision

- **A command, not an API route.** `apps/api/cmd/digest` runs the job once and exits. It lives in the Go module beside the API so it reuses the Firestore adapters. Scheduling it (Cloud Run job, Cloud Scheduler) is a later change.
- **A domain package with its own ports.** `internal/digest` owns `Invites`, `Accounts`, `Areas` and `Mailer`, and imports no other Medi package. Its `Service.Run` reads the invite list, then for each email looks up the accounts, reads their areas and sends one email. It walks the invite list, never the users, so a user with areas whose email was removed from the list is never visited.
- **One person's failure doesn't stop the run.** A failed account lookup, areas read or send is logged and counted, and the run goes on. Only an unreadable invite list stops it before anything is sent. The exit code is 1 when anything failed.
- **Emails are linked to user IDs through Firebase Auth.** `internal/digest/authaccounts` calls the Identity Toolkit admin call `accounts:lookup` with the email. Two accounts with one email get one email with all their areas. Rejected: writing the email onto `users/{uid}` when areas change. That changes the saved areas data model and the areas API, and leaves users who saved areas before the change without an email until they save again.
- **The only mailer is SMTP to Mailpit.** `internal/digest/smtpmail` sends each email in its own SMTP session, plain text, UTF-8, quoted-printable, with a 10-second timeout. It refuses any host but `127.0.0.1`, `localhost`, `::1` or compose's `mailpit`, since it uses no TLS and no login.
- **Local only, for now.** The command needs a `demo-` project, `FIRESTORE_EMULATOR_HOST` and `FIREBASE_AUTH_EMULATOR_HOST`. The Auth adapter uses the emulator's admin token and accepts only a `demo-` project. Sending real email and reading the real project need a free-tier email provider and IAM, which are later decisions.
- **Caps.** At most 100 recipients a run (`digest.MaxRecipients`); a longer invite list stops the run with nothing sent. The whole run has a 5-minute timeout; each Firestore and Auth call 5 seconds; a body is at most 64 KB.
- **Logs name a person by a short hash** (first 12 hex digits of the email's SHA-256), not the email.

## Consequences

- A developer can run the digest locally and read the result in Mailpit at http://localhost:8025.
- Each run costs, per invited email, one Auth lookup, one areas list and at most one send. For 10 friends that is trivial.
- At deploy, the job's service account will need read access to Firestore and to Firebase Auth users, and the Auth adapter will need a token source like `firestorerest`'s. A real mailer is a second adapter behind the same `Mailer` port.
- The email is a plain list. Forecasts, avalanche danger and the AI summary are added to `digest.Compose` later.
