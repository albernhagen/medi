# Security: stored avalanches and field reports

Covers `GET /avalanche/activity`, the stored reports behind it and `GET /avalanche/reports`, and the calls to Avalanche Canada that fill the store (MEDI-690, [ADR-0271](../architecture/adr/0271-stored-avalanche-records.md)). Code: `apps/api/internal/avalanchelog`, `apps/api/internal/providers/avcan/submissions.go`, `apps/api/cmd/api/avalancheactivity.go`.

## Entry points

| Entry point                                         | Who can reach it                                     | Authn/authz                                       | Note                                                                                      |
| --------------------------------------------------- | ---------------------------------------------------- | ------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `GET /avalanche/activity`                           | Signed-in callers                                    | Firebase ID token for an invited email (ADR-0062) | Rate limited per user; `days` is 7 or 30 only                                             |
| Outbound call to `api.avalanche.ca/min/submissions` | The API, the digest job and the `summarize` command  | HTTPS, no credentials                             | All of Canada; 15-second timeout; 8 MB body cap; 5,000 items; at most 31 days per request |
| Firestore `avalancheSources`                        | The API and the digest job, by their service account | IAM; `firestore.rules` deny every client          | Public reports, no user data                                                              |

## What is untrusted

Every report is a stranger's: its text can hold HTML, script, links or a person's name, and its codes, numbers and id can be anything.

## Mitigations in place

- The poster's `userID` and `username`, and photos, have no field in Medi's types, so they are dropped while the answer is decoded, in both shapes. Tests check the records, the answers and the logs for them.
- Logs hold only counts of reports, never their text or id.
- An id is used in a document's address only if it is letters, digits, `-` and `_`, at most 200 long. A report with any other id is dropped.
- Texts and lists are cut to fixed lengths, and a query that gets over 1 MB asks for fewer reports, so a very long report can't stop the others from loading.
- Positions, dates, sizes and counts are checked; a day after today is never used.
- The asked point never goes to Avalanche Canada.
- A caller can't multiply outbound calls: one run at a time holds a lease in Firestore, at most one per 30 minutes, or one a minute while the source fails.

## Open risks

| ID           | Risk                                                                                                          | Severity | Status | Mitigation / next step                                                                       |
| ------------ | ------------------------------------------------------------------------------------------------------------- | -------- | ------ | -------------------------------------------------------------------------------------------- |
| R-MEDI-690   | Medi keeps a report its author took down. It is hidden from every answer, but the record stays in Firestore   | low      | open   | Andy decides whether to erase it instead                                                     |
| R-MEDI-690-2 | A report taken down more than 7 days after its date stays visible, because Medi doesn't read those days again | low      | open   | Reading 30 days again would cover the longest span shown; decide with R-MEDI-690             |
| R-MEDI-690-3 | A reporter types a person's name in the title or text, and Medi stores it for good                            | low      | open   | The text is already public on Avalanche Canada's site, and only invited accounts see it here |
