# Security: prod project and Terraform base

Covers the prod GCP project, its Terraform state and its billing budget (MEDI-193, [ADR-0082](../architecture/adr/0082-prod-terraform-root-with-gcs-state-and-a-budget.md), [runbook](../runbooks/first-deploy.md)). Nothing serves users yet.

## Entry points

| Entry point                         | Who can reach it       | Authn/authz                                                    | Note                                                     |
| ----------------------------------- | ---------------------- | -------------------------------------------------------------- | -------------------------------------------------------- |
| State bucket `<project-id>-tfstate` | Project owners only    | Google IAM; uniform bucket-level access, public access blocked | Versioned; holds resource IDs and the billing account ID |
| `terraform apply` on `infra/prod`   | Andy, from his machine | His own `gcloud` user credentials (application default)        | No CI job or agent holds cloud credentials or applies    |

## Credentials and settings

- Andy's application default credentials, from `gcloud auth application-default login`, on his machine only. They can change the project and the billing account's budgets.
- The billing account ID is set in the gitignored `infra/prod/terraform.tfvars` and is never committed. It isn't a secret on its own, but the repo is public, so it stays out.
- No service account or key is made for Terraform.

## Mitigations in place

- `.gitignore` covers `*.tfvars`, `*.tfstate`, `*.tfplan` and `.terraform/`; the runbook checks it with `git check-ignore` before writing the file.
- The budget is applied in the same first `apply` as the project's APIs, before any resource that costs money.
- State versioning lets a bad state write be rolled back.

## Open risks

| ID           | Risk                                                                                                                                    | Likelihood | Status | Owner | Next step                                                                                                           |
| ------------ | --------------------------------------------------------------------------------------------------------------------------------------- | ---------- | ------ | ----- | ------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-193   | The budget only alerts. A runaway resource or leaked key keeps billing past $10 until Andy reads the email and acts                     | low        | open   | Andy  | Decide whether a later ticket adds a hard stop (Pub/Sub alert to a function that unlinks billing at 100%)           |
| R-MEDI-193-2 | Terraform runs on Andy's broad user credentials, so a mistaken plan can change anything in the project or the billing account's budgets | low        | open   | Andy  | Read the expected plan count before every apply (runbook); revisit with a scoped service account if CI ever applies |
