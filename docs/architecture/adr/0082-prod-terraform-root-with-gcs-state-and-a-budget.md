---
title: One prod Terraform root, state in a GCS bucket, and a $10 monthly budget applied first
status: proposed
date: 2026-12-27
---

# ADR-0082: One prod Terraform root, state in a GCS bucket, and a $10 monthly budget applied first

## Context

The brief asks for a single prod GCP project, every resource in Terraform, and a budget of about $10 a month set in Terraform. Medi has no cloud resources yet. MEDI-193 starts the first-deploy runbook and the Terraform base, so spending has a limit before anything that costs money exists.

## Decision

- **One root, `infra/prod`,** for the one prod project, in region `us-central1`. Shared pieces live in `infra/modules/`: `project-env` turns on the project's APIs, `project-budget` makes the budget. They follow andy-intelligence's modules of the same names.
- **Made by hand, outside Terraform:** the project, its billing link and the state bucket. Terraform needs a project and a bucket before it can run, so these come first, with `gcloud`, in the runbook. The APIs turned on by hand at the same time are then brought under Terraform.
- **State in Cloud Storage:** bucket `<project-id>-tfstate` in `us-central1`, versioning on, uniform access and public access blocked. The bucket and prefix (`prod`) are passed to `terraform init`, so the project ID isn't committed.
- **Budget:** `google_billing_budget` on the billing account, scoped to the prod project: $10 USD a month, alerts at 50%, 90% and 100% of actual spend, emailed to the billing account's admins and users. The amount is in code, not in `terraform.tfvars`.
- **Secrets stay local:** the billing account ID is a variable set in a gitignored `terraform.tfvars`; the repo has a `terraform.tfvars.example`.
- **Who applies:** Andy, by hand, with his own credentials, following `docs/runbooks/first-deploy.md`. Agents write Terraform and runbook steps but never run `terraform apply`. No CI job holds cloud credentials.

## Consequences

- A budget alerts; it doesn't stop spending. A hard stop (for example a function that unlinks billing at 100%) would need its own ticket (R-MEDI-193).
- The project and bucket aren't in Terraform, a small exception to "every resource in Terraform". Teardown deletes the project with `gcloud`, which removes the bucket with it.
- Later infra tickets add resources to `infra/prod` and a step to the runbook, each with its expected plan count.
- The Terraform version is pinned in `.terraform-version` and the provider in `infra/prod/.terraform.lock.hcl`. CI runs `terraform fmt`, `validate` and the plan-only tests in `infra/prod/tests`, which use a mock provider and no credentials.
- Only Andy merges changes under `infra/`.
