# Security: daily digest command

Covers `apps/api/cmd/digest` and its adapters `internal/digest/authaccounts`, `internal/digest/smtpmail` and `internal/digest/firestoresent` (MEDI-170, [ADR-0081](../architecture/adr/0081-plain-digest-command-over-smtp-to-mailpit.md); MEDI-172, [ADR-0090](../architecture/adr/0090-digest-sent-record-claimed-in-firestore.md)).

## Entry points

| Entry point                             | Who can reach it                                 | Authn/authz                                          | Note                                                                          |
| --------------------------------------- | ------------------------------------------------ | ---------------------------------------------------- | ----------------------------------------------------------------------------- |
| `digest` command                        | A developer on their own machine                 | None; needs a `demo-` project and both emulators     | Refuses a real project or a missing emulator setting before it connects       |
| Outbound: Auth emulator accounts:lookup | The command                                      | Emulator admin token `owner`; `demo-` project only   | 5-second timeout, 1 MB answer cap; the adapter can't reach Google's real Auth |
| Outbound: Firestore emulator            | The command (invites, saved areas, sent records) | Emulator admin token `owner`, through the adapters   | Same caps as the API's reads (ADR-0066, ADR-0067)                             |
| Outbound: SMTP                          | The command                                      | None; plain SMTP, no TLS, no login (Mailpit locally) | Only `127.0.0.1`, `localhost`, `::1` or `mailpit`; 10-second timeout          |

## Mitigations in place

- **No real mail, no real data.** The command and the Auth adapter accept only `demo-` projects on the emulators, and the mailer only a local host, so this version can't email a real person or read the real project.
- **Only invited emails get mail.** The run walks the invite list, so a removed user is never visited, even with saved areas left behind.
- **No header injection.** The recipient and sender must parse as one address with no line break; the subject is fixed and checked; the body is quoted-printable. Area names and place names are stripped of control characters before they go in the body.
- **Scheduled runs are bounded** (MEDI-171). The `digest-cron` service has no ports, a read-only filesystem and no capabilities, runs one command at a time with a 6-minute cap, and at most 1,440 runs a day (the 1-minute interval floor). It can only reach the emulators and Mailpit, like the command.
- **At most one email a day per person.** Each send needs a sent record that the run created itself; Firestore refuses a second create of `digestSent/{date}_{hash}`, so overlapping runs can't both send. When Firestore can't be reached the run sends nothing to that person.
- **Sent records hold no email.** The document ID carries the email's full SHA-256, and the fields only the date and the claim time. `firestore.rules` already deny every client.
- **Bounded work.** At most 100 recipients a run, at most 25 send attempts a run by default (`-send-cap`, 1 to 100), which stops the run and logs it, a 5-minute run timeout, 5-second Firestore and Auth calls, a 10-second send and a 64 KB body.
- **Personal data in logs.** Logs name a person by the first 12 hex digits of their email's SHA-256, not the email. A mail server's refusal text can still quote the address; that stays on the developer's terminal.

## Open risks

| ID           | Risk                                                                                                                                                                 | Severity | Status | Owner | Mitigation / next step                                                                                                                              |
| ------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | --------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-170   | Sending to real people later needs a real mail provider with credentials and a sender domain; a mistake there could mail strangers or leak the API key               | medium   | open   | Andy  | A later ticket adds the provider as a second `Mailer` adapter, with its key in Secret Manager, and keeps the invite-list walk and the cap           |
| R-MEDI-172   | A send the mail server accepted but reported as failed (for example a timeout after the message was queued) releases the record, so the next run sends a second copy | low      | open   | Andy  | Accepted: a rare duplicate beats a missed digest. A real provider adapter can pass an idempotency key, where the provider offers one                |
| R-MEDI-172-2 | A run killed outright between the claim and the end of the send leaves the record, so that person gets no digest that day                                            | low      | open   | Andy  | Accepted: the window is one send, and a normal stop finishes the send or releases the claim. A later run can't tell if the mail went out (ADR-0090) |
| R-MEDI-170-2 | At deploy the job needs to read Firebase Auth users (emails of every account), more than the API needs today                                                         | low      | open   | Andy  | Grant the job's own service account only the Auth read it needs, in Terraform; keep the API's account without it                                    |
