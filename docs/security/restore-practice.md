# Security: practice restore of the database

Covers `.github/workflows/restore-practice.yml` and its account `medi-restore` (MEDI-598, [ADR-0373](../architecture/adr/0373-practice-a-database-restore-from-github.md), [runbook](../runbooks/alerts.md#restore-the-database)).

## Entry points

| Entry point                             | Who can reach it                                   | Authn/authz                                                                                                             | Note                                                                                                    |
| --------------------------------------- | -------------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------- |
| `restore-practice.yml` (GitHub Actions) | A repo writer starts it; it runs after Andy agrees | Workload Identity Federation: only this workflow, on `main`, in the environment `apply`, becomes `medi-restore`; no key | Copies the newest backup into the database `restore-practice`, counts two collections, deletes the copy |

## Mitigations in place

- **The live database is out of reach.** `medi-restore` can read, change and delete only the database named `restore-practice`, by a condition on its role. Its other role lists backups and restores into a new database, and Google refuses a name that is in use. A Terraform test checks both, and the script's tests check that no call names `(default)`.
- **Nothing personal in the public log.** The script prints counts, times and status numbers. Of a refused call it prints the status, not Google's text.
- **The copy is deleted after each run,** also a failed one. If that fails, the run fails and says so, and the next run deletes it first. A run cancelled during a restore is the exception: it can leave the copy behind without saying so, because Google may refuse the delete until the restore is done and GitHub stops a cancelled run after 5 minutes. The [runbook](../runbooks/alerts.md#practice-it) says how to remove it.
- **Browsers can't read the copy.** `firestore.rules` is deployed for the live database only, and Firestore refuses every browser and mobile client of a database without rules. That is Google's behaviour as we know it; the build had no cloud access to try it. The copy exists for minutes.

## Open risks

- [R-MEDI-598](risks/R-MEDI-598.md): `medi-restore` can read a full copy of every user's data, and a cancelled run can leave that copy in place.
