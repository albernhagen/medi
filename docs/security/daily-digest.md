# Security: daily digest command

Covers `apps/api/cmd/digest` and its adapters `internal/digest/authaccounts` and `internal/digest/smtpmail` (MEDI-170, [ADR-0081](../architecture/adr/0081-plain-digest-command-over-smtp-to-mailpit.md); MEDI-174, [ADR-0094](../architecture/adr/0094-digest-html-with-forecasts-and-stored-summaries.md)).

## Entry points

| Entry point                             | Who can reach it                   | Authn/authz                                          | Note                                                                                                             |
| --------------------------------------- | ---------------------------------- | ---------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- |
| `digest` command                        | A developer on their own machine   | None; needs a `demo-` project and both emulators     | Refuses a real project or a missing emulator setting before it connects                                          |
| Outbound: Auth emulator accounts:lookup | The command                        | Emulator admin token `owner`; `demo-` project only   | 5-second timeout, 1 MB answer cap; the adapter can't reach Google's real Auth                                    |
| Outbound: Firestore emulator            | The command (invites, saved areas) | Emulator admin token `owner`, through the adapters   | Same caps as the API's reads (ADR-0066, ADR-0067)                                                                |
| Outbound: SMTP                          | The command                        | None; plain SMTP, no TLS, no login (Mailpit locally) | Only `127.0.0.1`, `localhost`, `::1` or `mailpit`; 10-second timeout                                             |
| Outbound: forecast sources              | The command                        | None; public APIs with Medi's User-Agent             | The API's own services and caps: Open-Meteo daily budget, per-source timeouts; one round per saved point per run |
| Outbound: Firestore emulator, summaries | The command                        | Emulator admin token `owner`                         | Reads `summaries/{shareKey}` only; never writes and never calls Claude                                           |

## Mitigations in place

- **No real mail, no real data.** The command and the Auth adapter accept only `demo-` projects on the emulators, and the mailer only a local host, so this version can't email a real person or read the real project.
- **Only invited emails get mail.** The run walks the invite list, so a removed user is never visited, even with saved areas left behind.
- **Untrusted text in HTML.** Area names, place names, key messages and summaries reach the HTML part only through `html/template`, which escapes them. Key messages pass the API's sanitizer and are then reduced to plain text, so no source markup reaches the email. Links are kept only when they start with `http://` or `https://`. A test sends `<script>`, `<img>` and a `javascript:` link and finds none in the HTML.
- **No Claude spend.** The command reads stored summaries with `summary.Latest` and has no summarizer.
- **No header injection.** The recipient and sender must parse as one address with no line break; the subject is fixed and checked; the body is quoted-printable. Area names and place names are stripped of control characters before they go in the body.
- **Bounded work.** At most 100 recipients a run, a 15-minute run timeout, 5-second Firestore and Auth calls, a 10-second send and a 192 KB body (both parts). Key messages are cut at 1,200 characters and weather at 3 days per area.
- **Personal data in logs.** Logs name a person by the first 12 hex digits of their email's SHA-256, not the email. A mail server's refusal text can still quote the address; that stays on the developer's terminal.

## Open risks

| ID           | Risk                                                                                                                                                   | Severity | Status | Owner | Mitigation / next step                                                                                                                    |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------ | -------- | ------ | ----- | ----------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-170   | Sending to real people later needs a real mail provider with credentials and a sender domain; a mistake there could mail strangers or leak the API key | medium   | open   | Andy  | A later ticket adds the provider as a second `Mailer` adapter, with its key in Secret Manager, and keeps the invite-list walk and the cap |
| R-MEDI-170-2 | At deploy the job needs to read Firebase Auth users (emails of every account), more than the API needs today                                           | low      | open   | Andy  | Grant the job's own service account only the Auth read it needs, in Terraform; keep the API's account without it                          |
