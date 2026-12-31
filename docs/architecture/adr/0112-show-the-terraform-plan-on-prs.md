---
title: Infra PRs show their Terraform plan, made by an account that can only read
status: proposed; its applies by Andy superseded by ADR-0124, and planning a PR that changes infra/ without Andy's approval by ADR-0255
date: 2026-12-29
---

# ADR-0112: Infra PRs show their Terraform plan, made by an account that can only read

## Context

Andy merges and applies every infrastructure change. Until now a PR only claimed what its plan would say, and Andy had to run it to know.

## Decision

- **`terraform-plan.yml` plans every PR into `main` that changes `infra/prod` or `infra/modules`,** and shows the counts and the names of the resources that would change. No values, because the repo is public.
- **It compares with the last apply, not with what is live** (`-refresh=false`). The account then needs the state and almost nothing else, instead of read access to the whole project and the billing account.
- **The account and the settings sit in a GitHub environment, `plan`.** Andy Intelligence's secrets check opens it only to `main` and to PRs from this repo that change no workflow. This is the pattern andy-intelligence uses for its own plans.
- **Andy still runs every apply.**

## Rejected

- **A full plan with refresh:** it needs `roles/viewer`, `roles/iam.securityReviewer` and a role on the billing account, for a check on drift that Andy's own plan does before each apply.
- **Applying on merge:** Andy decided to approve each apply.
- **One GitHub secret per setting:** a new setting would need a workflow change. One copy of `terraform.tfvars` doesn't.

## Consequences

- Something changed by hand in Google Cloud doesn't show in the PR's plan.
- After a change to `terraform.tfvars`, `connect-plan.sh` has to run again, or the PR's plan is off.
- A PR that changes both a workflow and `infra/prod` gets no plan. Its check says so.
