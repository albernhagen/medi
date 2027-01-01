---
id: R-MEDI-598
severity: low
status: open
owner: Andy
---

**Risk:** `medi-restore`, the account of the practice restore, can restore any backup from the last 7 days and read the copy, so it reaches every user's areas and the invite list. A hostile change to the workflow or its script that Andy merges and approves could print them in a public log. The role that restores can't be limited to one database name, so the account could also make other databases, which cost money until someone deletes them. A run cancelled during a restore can also leave the full copy behind without saying so.

**Mitigation / next step:** Google lets only this workflow on `main` become the account, each run waits for Andy, and only Andy merges changes to the workflow and the script. The account can't read or delete any database but the copy. After a cancelled run, run the workflow again or delete the copy ([runbook](../../runbooks/alerts.md#practice-it)).

Part of [the practice restore](../restore-practice.md).
