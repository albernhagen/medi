# Daily digest (first version)

A Go command sends each invited user with at least one saved area a plain-text email that lists their areas: name, place name and point. It runs only against the local stack and delivers to Mailpit, the local test inbox (MEDI-170, [ADR-0081](../architecture/adr/0081-plain-digest-command-over-smtp-to-mailpit.md)).

## Who gets an email

- Exactly one email per invited email address that has at least one saved area. Two sign-in accounts with the same email share one email.
- An invited user with no saved areas, or who never signed in, gets nothing.
- A user who still has saved areas but whose email was removed from the invite list gets nothing.
- If the account lookup, the areas read or the send fails for one person, the command logs it and goes on with the rest. It exits with code 1 when anything failed.
- More than 100 invited emails stops the run before anything is sent.

## At most one a day

The job will run every 15 minutes, so it must never email anyone twice, even when two runs overlap (MEDI-172, [ADR-0090](../architecture/adr/0090-digest-sent-record-claimed-in-firestore.md)).

- Before sending, the run claims a sent record in Firestore for the person and the digest's date in America/Denver (`digestSent/{YYYY-MM-DD}_{SHA-256 of the email}`). Firestore creates a document only if none exists, so when two runs claim at once exactly one wins. The other skips that person and counts them as "already had today's".
- If the send fails, the run deletes the record, so the next run sends to that person.
- If the claim itself fails (Firestore down), the run skips that person rather than risk a second email.
- On a normal stop (SIGTERM or Ctrl-C) the run finishes the send it is in, or releases its claim if that send fails, then stops. A run killed outright in the middle of a send leaves it, so that person gets no digest that day.
- A new Denver date is a new record, so each person gets the next day's digest. Old records stay; each is a few bytes.
- Each run tries at most `-send-cap` sends (default 25, 1 to 100). At the cap it logs `digest: send cap reached; stopping this run`, prints it, and exits with code 1. The people it didn't reach have no record, so the next run sends to them.

## Run it

With the local stack up (`docker compose up -d firebase-emulators mailpit`), an invited test account that has signed in and saved an area ([local-dev runbook](../runbooks/local-dev.md)), from `apps/api`:

```sh
FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099 \
  go run ./cmd/digest -project demo-medi
```

It prints, for example, `Sent 1 of 2 invited in project demo-medi to 127.0.0.1:1025; 1 had no saved areas, 0 already had today's, 0 failed.` Run it again the same day and it sends nothing. To send again locally, delete the `digestSent` collection in the emulator UI at http://localhost:4000/firestore.

Flags: `-smtp` (default `127.0.0.1:1025`; only `127.0.0.1`, `localhost`, `::1` or `mailpit` are allowed), `-from` (default `Medi <digest@medi.local>`) and `-send-cap` (default 25).

Check the result in Mailpit's inbox at http://localhost:8025, or its API:

```sh
curl -s http://localhost:8025/api/v1/messages | jq '.messages[] | {To, Subject}'
```

## The email

Subject `Your Medi areas`. The body says how many areas you have and lists them sorted by name, for example `- Alta (Alta, Utah): 40.5884, -111.6386`. Forecasts and summaries come in a later version.

## Code

- `apps/api/internal/digest`: who gets an email, and the email's text. Owns the ports.
- `apps/api/internal/digest/authaccounts`: finds the user IDs for an email in the Firebase Auth emulator.
- `apps/api/internal/digest/smtpmail`: sends over SMTP to Mailpit.
- `apps/api/internal/digest/firestoresent`: claims and releases the sent records in Firestore.
- `apps/api/cmd/digest`: the command; reads the invite list and saved areas through the existing Firestore adapters.

Security: [docs/security/daily-digest.md](../security/daily-digest.md).
