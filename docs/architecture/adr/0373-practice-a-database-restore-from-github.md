---
title: A database restore is practiced from GitHub, by an account that can only reach the copy
status: proposed
date: 2027-01-01
---

# ADR-0373: A database restore is practiced from GitHub, by an account that can only reach the copy

## Context

The database is backed up every day ([ADR-0111](0111-alerts-backups-rollback-and-a-spending-stop.md)), but no backup has ever been restored. A restore meant typing commands, and Andy asked never to run commands. A restored copy holds every user's data, and the repo's job logs are public.

## Decision

- **`restore-practice.yml` is started by hand, on `main`, and waits for Andy** in the GitHub environment `apply`. It restores the newest backup into a separate database named `restore-practice`, counts the `users` and `invites` in it, and deletes it. It fails when the newest backup is older than 2 days, or when either count is 0.
- **It runs as its own account, `medi-restore`, with no key.** Google lets a job become that account only if it is this workflow, on `main`, in that environment.
- **Google enforces that the live database is out of reach.** One role lists backups and restores one into a new database; Google never restores over a database that exists. The other role, which reads and deletes, has a condition on the name `restore-practice`.
- **The copy is deleted in a step of its own,** which also runs when the check fails, runs out of time or is cancelled. A run that finds an old copy deletes it first. GitHub stops a cancelled run after 5 minutes, so a run cancelled during a restore can leave the copy behind without saying so.
- **Only counts, times and status numbers are printed,** never what Google answered.

## Options not taken

- **The Terraform apply account.** It owns the project, so only the script would protect the live database. Google also accepts it from `terraform-apply.yml` only, so it would have needed a Terraform change too.
- **A practice on a schedule.** Every run would make a copy of all user data with nobody watching.
- **Restoring over the live database from GitHub.** It deletes the live data first. The runbook keeps those steps for when that data is already useless.

## Consequences

- The workflow works only after the Terraform change that makes the account is applied.
- A practice costs [$0.20 per GiB restored](https://cloud.google.com/firestore/pricing), less than a cent at Medi's size, and storage for the minutes the copy exists.
- The number of users and invites is public in the log.
- The restoring role can't be limited to one database name, so the account could make other new databases. It couldn't read or delete them ([R-MEDI-598](../../security/risks/R-MEDI-598.md)).
