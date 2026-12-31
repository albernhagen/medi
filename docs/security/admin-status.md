# Security: admin status

Covers `GET /admin/status`, the Admin page's Status section and the `jobRuns` collection (MEDI-609, [ADR-0258](../architecture/adr/0258-each-daily-job-records-its-last-run.md)). Feature: [admin-status.md](../features/admin-status.md). The owner check itself is in [invites.md](invites.md).

## Entry points

| Entry point                       | Who can reach it              | Authn/authz                                                                           | Note                                                              |
| --------------------------------- | ----------------------------- | ------------------------------------------------------------------------------------- | ----------------------------------------------------------------- |
| `GET /admin/status`               | The owner                     | Sign-in, then the verified email equals `MEDI_OWNEREMAIL`; 403 `not_owner` otherwise  | Takes no input; 7 Firestore reads, within the per-user rate limit |
| Web page `/admin`, Status section | The owner; anyone else 404    | The web server asks `GET /me` before rendering; the API checks again                  | Read only: no button, form or action                              |
| Firestore `jobRuns/{job}`         | The three daily jobs, the API | The Cloud Run service accounts they already have; `firestore.rules` deny every client | No new permission                                                 |

## Mitigations in place

- **Nothing personal or secret.** A job's record is a time and a yes or no. The route adds only counts and caps. It never sends an error's text, an email, a key, a project name or a video title; tests check that text from a failed read reaches neither the answer nor the page.
- **It can't spend.** The route reads the count documents directly and has no way to add to one. It calls no data source and no Google Cloud API. A test checks every request it makes.
- **It can't break a job.** The record is written after the job's work. A refused, slow or failed write is logged and the exit code stays the same. No job reads a record.
- **Fails quietly.** All reads share a 5-second limit, and one failed read makes only its own line unknown.

## Open risks

| ID         | Risk                                                                                                          | Severity | Status | Owner | Mitigation / next step                                                                                                                                       |
| ---------- | ------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| R-MEDI-609 | The page can say a job worked for up to 26 hours after its schedule stops, so the owner may trust it too long | low      | open   | Andy  | Accept: the line always shows when the last run finished. An alert email reports a failed run of any job and, for the morning email, no good run in 23 hours |
