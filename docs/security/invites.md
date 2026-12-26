# Security: invite list in Firestore

Covers the `invites` collection, the API's reads of it (`apps/api/internal/auth/firestoreinvites`), the `invite` command (`apps/api/cmd/invite`) and `firestore.rules` (MEDI-94, [ADR-0066](../architecture/adr/0066-invite-list-in-firestore.md)).

## Entry points

| Entry point                            | Who can reach it                                       | Authn/authz                                                                       | Note                                                                                                |
| -------------------------------------- | ------------------------------------------------------ | --------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------- |
| Outbound: Firestore REST API           | The API, on a signed-in request without a fresh answer | Cloud Run service account token from the metadata server; emulator: admin `owner` | 5-second timeout, 1 MB cap; any answer but found or not found is 503                                |
| Outbound: metadata server token        | The API on Cloud Run                                   | `Metadata-Flavor: Google`; plain HTTP to `metadata.google.internal`               | Token reused until a minute before expiry; 64 KB cap                                                |
| `invite` command                       | Whoever runs it with a token for the project           | `GOOGLE_OAUTH_ACCESS_TOKEN` (the person's gcloud token); emulator: admin `owner`  | Needs `-project`; refuses demo-/real mix-ups; prints the project it changed                         |
| Firestore from a browser or app client | Anyone with the project ID                             | `firestore.rules`: deny every read and write                                      | Rules don't bind service accounts or the emulator admin, so only the API and command touch the data |

## Mitigations in place

- **Personal data.** The document ID is the email's SHA-256, so URLs and logs that carry an ID don't show the email. Adapter errors drop the URL. The API logs the error, never the email or the ID. The repo, tests and docs use only `example.com` addresses; there is no seed file.
- **Fail closed.** A Firestore error, timeout or odd status is `ErrInvitesUnavailable`, answered 503; nobody is let in on an error. A yes is remembered for at most 60 seconds, so a removed email is refused within a minute.
- **Emulator only locally.** `FIRESTORE_EMULATOR_HOST` makes the API use the emulator's admin token over plain HTTP. The API refuses to start with it unless `MEDI_APP_ENVIRONMENT=local`, `K_SERVICE` is unset and the project starts with `demo-`. With the Auth emulator on, it must also be set, so a local API never reads a real database.
- **The command can't change the wrong project quietly.** It has no default project, refuses a `demo-` project without the emulator and a real project with it, checks the email before it connects, and prints the project in every answer.
- **Bounded work.** One read per email per 60 seconds after a yes, and per 5 seconds after a no, however many requests arrive; at most 1,000 emails remembered. `list` reads at most 3,000 documents.
- **Least privilege (for M8).** The API needs only read access (`roles/datastore.viewer`); writes come from Andy's own login through the command.

## Open risks

| ID          | Risk                                                                                                                                            | Severity | Status | Owner | Mitigation / next step                                                                                          |
| ----------- | ----------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | --------------------------------------------------------------------------------------------------------------- |
| R-MEDI-94   | Someone with many Google accounts and no invite makes the API read Firestore once per account every 5 seconds, so a flood costs reads and quota | medium   | open   | Andy  | The per-client rate limit owed before deploy (R3, R-MEDI-95); Firestore's free tier and the GCP budget cap cost |
| R-MEDI-94-2 | The API's service account gets more than read access to Firestore at deploy (M8), so a bug in the API could change the invite list              | low      | open   | Andy  | Grant `roles/datastore.viewer` only, in Terraform, when the real project is made                                |
