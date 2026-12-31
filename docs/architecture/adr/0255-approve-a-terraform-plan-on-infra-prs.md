---
title: A PR that changes infra/ is planned only after Andy approves that run
status: proposed
date: 2026-12-31
---

# ADR-0255: A PR that changes infra/ is planned only after Andy approves that run

## Context

Planning runs the PR's own code under `infra/`, with read access to the Terraform state and `terraform.tfvars`. Since AI-1451, Andy Intelligence's secrets check refuses the `plan` environment to a PR that changes `infra/` unless the repository's owner approved that run in an environment named `plan-approval`. Medi's workflow didn't ask, so its infrastructure PRs got no plan.

## Decision

This copies the pattern of andy-intelligence's own workflow (ADR-0720 there). [ADR-0112](0112-show-the-terraform-plan-on-prs.md) planned such a PR without asking; that part is replaced, and the rest stands.

- **A `plan-approval` job waits for Andy** on a PR that changes a file under `infra/` and can be planned. It has no permissions, secrets or cloud sign-in.
- **`plan` starts after it.** GitHub takes one answer per run, so `plan` must not be asked for while the approval is open.
- **No wait** for a run started by hand on `main`, or a PR that changes only `firestore.rules`: neither runs a PR's code.
- **A new commit cancels the older run,** which would otherwise wait up to 30 days.
- **Neither job is a required check.** A PR can merge without a plan; the apply still waits for Andy (ADR-0124).

## Rejected

- **Putting required reviewers on `plan` itself:** `terraform-apply.yml` uses it on every merge, and runs on `main` would wait too.

## Consequences

- Andy approves twice for one infrastructure change: the plan on the PR, then the apply.
- Andy creates the `plan-approval` environment once, in the browser.
