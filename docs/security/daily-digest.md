# Security: daily digest command

Covers `apps/api/cmd/digest` and its adapters `internal/digest/authaccounts` and `internal/digest/smtpmail` (MEDI-170, [ADR-0081](../architecture/adr/0081-plain-digest-command-over-smtp-to-mailpit.md)).

## Entry points

| Entry point                                     | Who can reach it                      | Authn/authz                                             | Note                                                                                                                                                                      |
| ----------------------------------------------- | ------------------------------------- | ------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `digest` command                                | A developer on their own machine      | None; needs a `demo-` project and both emulators        | Refuses a real project or a missing emulator setting before it connects                                                                                                   |
| Outbound: Auth emulator accounts:lookup         | The command                           | Emulator admin token `owner`; `demo-` project only      | 5-second timeout, 1 MB answer cap; the adapter can't reach Google's real Auth                                                                                             |
| Outbound: Firestore emulator                    | The command (invites, saved areas)    | Emulator admin token `owner`, through the adapters      | Same caps as the API's reads (ADR-0066, ADR-0067)                                                                                                                         |
| Outbound: SMTP                                  | The command                           | None; plain SMTP, no TLS, no login (Mailpit locally)    | Only `127.0.0.1`, `localhost`, `::1` or `mailpit`; 10-second timeout                                                                                                      |
| Outbound: Resend (`internal/digest/resendmail`) | The digest job, once wired (MEDI-204) | Bearer API key `MEDI_RESEND_APIKEY` from Secret Manager | HTTPS to `api.resend.com`; 10-second timeout, 64 KB answer cap, no redirects (MEDI-203, [ADR-0088](../architecture/adr/0088-resend-mailer-with-a-firestore-daily-cap.md)) |

## Mitigations in place

- **No real mail, no real data.** The command and the Auth adapter accept only `demo-` projects on the emulators, and the mailer only a local host, so this version can't email a real person or read the real project.
- **Only invited emails get mail.** The run walks the invite list, so a removed user is never visited, even with saved areas left behind.
- **No header injection.** The recipient and sender must parse as one address with no line break; the subject is fixed and checked; the body is quoted-printable. Area names and place names are stripped of control characters before they go in the body.
- **Bounded work.** At most 100 recipients a run, a 5-minute run timeout, 5-second Firestore and Auth calls, a 10-second send and a 64 KB body.
- **Personal data in logs.** Logs name a person by the first 12 hex digits of their email's SHA-256, not the email. A mail server's refusal text can still quote the address; that stays on the developer's terminal.

## Open risks

| ID           | Risk                                                                                                                                                   | Severity | Status | Owner | Mitigation / next step                                                                                                                    |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------ | -------- | ------ | ----- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-170   | Sending to real people later needs a real mail provider with credentials and a sender domain; a mistake there could mail strangers or leak the API key | medium   | open   | Andy  | A later ticket adds the provider as a second `Mailer` adapter, with its key in Secret Manager, and keeps the invite-list walk and the cap |
| R-MEDI-170-2 | At deploy the job needs to read Firebase Auth users (emails of every account), more than the API needs today                                           | low      | open   | Andy  | Grant the job's own service account only the Auth read it needs, in Terraform; keep the API's account without it                          |
| R-MEDI-203   | A bug or loop could send many emails and use up the shared Resend free limit (100 a day) or mail strangers                                             | medium   | open   | Andy  | 50 a UTC day, counted in Firestore before each send, fail closed; the invite-list walk and 100-recipient cap stay                         |
| R-MEDI-203-2 | The Resend key leaks through logs or errors, or follows a redirect                                                                                     | medium   | open   | Andy  | Never logged; errors hold the HTTP status only; no redirects; the key is a secret set up in Terraform and the runbook, not in the repo    |
