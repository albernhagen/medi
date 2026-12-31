---
title: An approved Terraform apply survives merges that keep its plan
status: proposed
date: 2026-12-31
---

# ADR-0280: An approved Terraform apply survives merges that keep its plan

## Context

Andy approves each Terraform apply in GitHub ([ADR-0124](0124-apply-terraform-from-github-after-andys-approval.md)). An approved run stopped when `main` had any newer infrastructure file, so that an old run couldn't put old infrastructure back. On 2026-12-30 Andy had to approve one small change three times, because other merges had only edited a comment in `firestore.rules`.

The run also compared only counts and resource names with what Andy approved. A changed value in the same resource would have passed.

## Decision

This replaces "applies only if the counts and names are still the approved ones" in ADR-0124. The rest stands.

- **The approved job plans from the newest `main`,** not from its own commit. A late or repeated run can't bring old infrastructure back.
- **It applies only if the counts, the names and a fingerprint of the plan are the approved ones.** Otherwise it stops, and the newest run asks Andy.
- **The fingerprint is one hash of what the plan would do:** each changed resource's address and actions, its planned values, and the changed outputs. For an update, only the values it changes count, because a deploy may change the others while the apply waits.
- **The hash is keyed** (HMAC-SHA-256) with the `TFVARS` secret, which both jobs have. It holds the billing account's ID, 18 hex digits that aren't public, so nobody can test a guess of a private value against the public hash.
- **When the plan hides something, any newer infrastructure code stops the run.** Terraform can't show a value that is known only during the apply, one that the provider keeps out of plans, or what a provisioner (a program run with a resource) does. The fingerprint then also covers the code. IDs that Google picks for a new resource don't count as hidden.
- **The first job still refuses a commit with older infrastructure than `main`,** so Andy is asked only about the newest. Whole comment lines in `firestore.rules` no longer count there, as in `firestore.tf`.

## Rejected

- **Ignoring only the comments:** any other harmless change would still cost an approval.
- **Applying the approved commit when the plans match:** `main` would then hold code that was never the applied one.
- **Holding merges while an apply waits:** not needed once an approval survives harmless ones.
- **A new secret for the key:** Andy would have to make it and keep two copies the same. `TFVARS` is already in both places.
- **A plain hash:** anyone could test guesses of an email address against it.

## Consequences

- The approved job runs newer `infra/` code as the project's owner to make its plan, before it knows whether the plan is the approved one. Andy merges every change there. See R-MEDI-596 in [prod-infra.md](../../security/prod-infra.md).
- If the copies of `TFVARS` in the two environments differ, every apply is refused. Differences in line ends don't matter.
- A block made by `dynamic` whose number of entries is known only during the apply doesn't count as hidden, because Terraform's plan doesn't show that the code sets it. Medi has none.
- A failure while making the fingerprint gives no reason in the log, because the reason can quote a private value.
