# Security: admin status

Covers `GET /admin/status`, the Admin page's Status section and the `jobRuns` collection (MEDI-609, [ADR-0258](../architecture/adr/0258-each-daily-job-records-its-last-run.md)), and the candidate official places made from every user's saved areas (MEDI-848, [ADR-0941](../architecture/adr/0941-the-owner-sees-shared-custom-spots.md)). Feature: [admin-status.md](../features/admin-status.md). The owner check itself is in [invites.md](invites.md).

## Entry points

| Entry point                       | Who can reach it              | Authn/authz                                                                           | Note                                                                                                                          |
| --------------------------------- | ----------------------------- | ------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------- |
| `GET /admin/status`               | The owner                     | Sign-in, then the verified email equals `MEDI_OWNEREMAIL`; 403 `not_owner` otherwise  | Takes no input; 7 reads, two queries for the newest video and one capped query of saved areas, within the per-user rate limit |
| Web page `/admin`, Status section | The owner; anyone else 404    | The web server asks `GET /me` before rendering; the API checks again                  | Read only: no button, form or action                                                                                          |
| Firestore `jobRuns/{job}`         | The three daily jobs, the API | The Cloud Run service accounts they already have; `firestore.rules` deny every client | No new permission                                                                                                             |

## Mitigations in place

- **Job and cap lines hold nothing personal or secret.** A job's record is a time and a yes or no. The route adds only counts and caps. It never sends an error's text, an email, a key, a project name or a video title; tests check that text from a failed read reaches neither the answer nor the page.
- **It can't spend from a cap.** The route reads the count documents directly and has no way to add to one. It calls no data source and no Google Cloud API. A test checks every request it makes.
- **The video line holds counts only** (MEDI-907). The newest video's date, how many counties have a summary of it, and the rules that refused the others, which are fixed text in the code. No text from the transcript or Claude, and no county or area.
- **Candidate places are coarse.** A row is a name, a point to 2 decimals, an elevation to 100 ft and a count, and only for a spot at least two users saved. No user ID, email or saved point is in the answer or the logs; a test checks both. A name with 7 or more digits is never used, so a name that is a pin's coordinates doesn't show. Claude's `get_admin_status` doesn't get the rows, so no other user's text reaches Claude.
- **Candidate places are bounded.** The query stops past 2,500 areas, and the list holds 50 rows. Each load of the page costs one Firestore read per saved area (at most 625 for 25 users).
- **It can't break a job.** The record is written after the job's work. A refused, slow or failed write is logged and the exit code stays the same. No job reads a record.
- **Fails quietly.** All reads share a 5-second limit, and one failed read makes only its own line unknown.

## Open risks

- [R-MEDI-609](risks/R-MEDI-609.md): the page can say a job worked for up to 26 hours after its schedule stops.
- [R-MEDI-848](risks/R-MEDI-848.md): the owner sees a name a user typed, and with few users can guess who.
- [R-MEDI-848-2](risks/R-MEDI-848-2.md): places saved before this were saved under "Only you see it".
