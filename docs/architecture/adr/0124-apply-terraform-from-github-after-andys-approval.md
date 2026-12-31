---
title: Terraform is applied from GitHub, each time after Andy approves the plan
status: proposed; its check that only the counts and names are the approved ones superseded by ADR-0280
date: 2026-12-29
---

# ADR-0124: Terraform is applied from GitHub, each time after Andy approves the plan

## Context

After [ADR-0110](0110-deploy-from-github-actions-and-terraform-never-picks-the-image.md) the app deploys itself, but an infrastructure change still needed Terraform on Andy's laptop. On 2026-12-29 Andy asked never to run commands locally. Earlier that day Andy chose to approve each apply, and that stands.

## Decision

This replaces "Andy runs every `terraform apply`" in ADR-0110 and [ADR-0112](0112-show-the-terraform-plan-on-prs.md). The rest of both stands.

- **`terraform-apply.yml` runs when a merge changes `infra/prod` or `infra/modules`.** Its first job plans against what is live and shows counts and resource names. When nothing changes, it ends there.
- **The second job waits for Andy in the GitHub environment `apply`.** It then plans again, and applies only if the counts and names are still the approved ones.
- **Two accounts, no keys.** `medi-tf-check` can read the whole project. `medi-tf-apply` owns it. Google lets a job become the owner only if it is this workflow, on `main`, in that environment.
- **Changed settings ship themselves:** the apply starts a deploy when a service's settings changed.
- **The settings in `terraform.tfvars` live in GitHub now,** as a secret in the environments `plan` and `apply`.

## Rejected

- **Applying on merge without a second approval:** Andy chose to approve each apply. Only the plan against what is live shows what will really happen, and it exists only after the merge.
- **Passing the plan file from one job to the next:** it holds private values, and anyone can download a public repo's artifacts.
- **A narrower role than owner:** Terraform manages the project's IAM here. An account that can do that can make itself owner.

## Consequences

- Whoever controls Andy's GitHub account can now change everything in the project. Before, that took Andy's Google account.
- Andy approves counts and names, not values. The values are in the PR.
- The three grants on the billing account are outside Terraform. Granting them takes a billing administrator, and no account in GitHub should be one. `connect-apply.sh` makes them.
- `infra/dns`, one record at Cloudflare, is still applied from a laptop. It has no reason to change.
