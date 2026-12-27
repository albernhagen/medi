# Runbook: first deploy

This guide takes Medi from an empty Google Cloud account to a running prod project, one step at a time. The $10 monthly budget goes in first, before anything that can cost money. Later tickets add their own steps below the last one here. Why it is set up this way: [ADR-0082](../architecture/adr/0082-prod-terraform-root-with-gcs-state-and-a-budget.md). Risks: [docs/security/prod-infra.md](../security/prod-infra.md).

Andy runs every step by hand. Agents write the Terraform and this page, but never run `terraform apply`.

## What you end up with

- A GCP project for prod (for example `medi-prod-4821`), with billing linked. Region `us-central1`.
- A Cloud Storage bucket `<project-id>-tfstate` that holds the Terraform state, with versioning on.
- A Terraform root, `infra/prod`, that manages the project's APIs and a billing budget: $10 a month, with email alerts at 50%, 90% and 100% of it.

The budget sends alerts. It does not stop spending. Past $10 the project keeps running and keeps billing until you act (R-MEDI-193 in [prod-infra.md](../security/prod-infra.md)).

## Before you start

| Need                                           | Check                                                                                                           |
| ---------------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| A Google account with a billing account        | `gcloud billing accounts list` shows one with `OPEN: True`. Its currency must be USD, or the budget step fails. |
| Billing Account Administrator role on it       | You made the billing account, or its admin granted the role. Budgets need it.                                   |
| `gcloud` CLI                                   | `gcloud version`                                                                                                |
| Terraform, the version in `.terraform-version` | `terraform version`. `tenv tf install` reads the file and installs it.                                          |
| A clean checkout of `main`                     | `git status` says nothing to commit.                                                                            |

Set these in your shell for the rest of the guide. Pick a project ID that is free worldwide: 6 to 30 characters, lowercase letters, digits and hyphens, starting with a letter.

```sh
export PROJECT_ID=medi-prod-4821          # your choice
export BILLING_ACCOUNT_ID=XXXXXX-XXXXXX-XXXXXX  # from gcloud billing accounts list
export REGION=us-central1
```

Keep the billing account ID out of the repo, issues and PRs. It goes only in your shell and in the gitignored `terraform.tfvars`.

## Costs

| Item                  | Cost                                                                                        |
| --------------------- | ------------------------------------------------------------------------------------------- |
| Project, APIs, budget | Free                                                                                        |
| State bucket          | Under 1 MB of Standard storage in `us-central1`; inside the free tier (5 GB a month), so $0 |
| Steps added later     | Each later step lists its own cost. The whole project stays inside the $10 budget.          |

## Step 1: create the project and link billing

```sh
gcloud auth login
gcloud auth application-default login
gcloud projects create "$PROJECT_ID" --name="Medi prod"
gcloud billing projects link "$PROJECT_ID" --billing-account="$BILLING_ACCOUNT_ID"
gcloud config set project "$PROJECT_ID"
gcloud services enable \
  billingbudgets.googleapis.com cloudbilling.googleapis.com \
  cloudresourcemanager.googleapis.com serviceusage.googleapis.com storage.googleapis.com
gcloud auth application-default set-quota-project "$PROJECT_ID"
```

The APIs are turned on by hand here because Terraform needs them to run at all. Step 4 brings them under Terraform. The last command makes the budget API count your calls against this project, which it requires.

Check:

```sh
gcloud billing projects describe "$PROJECT_ID" --format="value(billingEnabled)"
```

It prints `True`.

## Step 2: create the state bucket

```sh
gcloud storage buckets create "gs://$PROJECT_ID-tfstate" \
  --location="$REGION" --uniform-bucket-level-access --public-access-prevention
gcloud storage buckets update "gs://$PROJECT_ID-tfstate" --versioning
```

Versioning keeps every older copy of the state, so a bad write can be undone (see [Rollback](#rollback)).

Check:

```sh
gcloud storage buckets describe "gs://$PROJECT_ID-tfstate" \
  --format="yaml(location,versioning_enabled,public_access_prevention,uniform_bucket_level_access)"
```

It shows `location: US-CENTRAL1`, `versioning_enabled: true`, `public_access_prevention: enforced` and `uniform_bucket_level_access: true`.

## Step 3: write terraform.tfvars

```sh
cd infra/prod
cp terraform.tfvars.example terraform.tfvars
```

Fill in `project_id` and `billing_account_id` with the values from your shell. Leave `region` as `us-central1`.

Check that git ignores it:

```sh
git check-ignore -v terraform.tfvars
```

It prints the `.gitignore` line `*.tfvars`. If it prints nothing, stop: the file would be committed.

## Step 4: apply the base and the budget

From `infra/prod`:

```sh
terraform init -backend-config="bucket=$PROJECT_ID-tfstate" -backend-config="prefix=prod"
terraform plan -out=base.tfplan
```

Expected plan: **6 to add, 0 to change, 0 to destroy**. The 6 are five `google_project_service` resources (the APIs from step 1) and one `google_billing_budget`. Any other count, or anything to change or destroy, means stop and find out why before you apply.

```sh
terraform apply base.tfplan
rm base.tfplan
```

`infra/prod/.terraform.lock.hcl` is committed and pins the provider. If `git status` shows that `init` changed it, stop and find out why. Never commit `terraform.tfvars`, `*.tfplan` or `.terraform/` (all gitignored).

Check:

```sh
terraform plan
```

It ends with `No changes. Your infrastructure matches the configuration.`

```sh
gcloud storage ls "gs://$PROJECT_ID-tfstate/prod/"
```

It lists `default.tfstate`: the state is in the bucket, not on your machine.

## Step 5: check the budget

In the console, open Billing, then Budgets & alerts. The budget `medi-prod monthly` shows $10.00 a month, scoped to your project, with thresholds at 50%, 90% and 100% of actual spend. Or from the shell:

```sh
gcloud billing budgets list --billing-account="$BILLING_ACCOUNT_ID" \
  --format="yaml(displayName,amount,thresholdRules)"
```

It shows `units: '10'` in `USD` and three threshold rules: `0.5`, `0.9` and `1.0`.

Alerts go by email to the billing account's admins and users, which includes you.

## Rollback

Undo the last step that went wrong. Nothing here deletes data that later steps depend on.

| What went wrong                                      | Undo                                                                                                                                                                                                                                                                                                      |
| ---------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A Terraform change you don't want (step 4 or later)  | Revert its commit on `main`, then `terraform plan` (check it shows only the reverse of the change) and `terraform apply`.                                                                                                                                                                                 |
| `apply` stopped part way                             | Run `terraform plan` again. It shows what is left; fix the cause and apply. Don't edit the state by hand.                                                                                                                                                                                                 |
| `Error acquiring the state lock` after a crash       | Make sure no other `terraform` is running, then `terraform force-unlock <LOCK_ID>` with the ID from the error.                                                                                                                                                                                            |
| The state file is damaged or wrong                   | List its versions with `gcloud storage ls -a "gs://$PROJECT_ID-tfstate/prod/default.tfstate"`, then copy the last good one back over it: `gcloud storage cp "gs://$PROJECT_ID-tfstate/prod/default.tfstate#<GENERATION>" "gs://$PROJECT_ID-tfstate/prod/default.tfstate"`. Run `terraform plan` to check. |
| Wrong billing account linked (step 1)                | `gcloud billing projects link "$PROJECT_ID" --billing-account=<right ID>`.                                                                                                                                                                                                                                |
| The bucket was made with the wrong settings (step 2) | Before step 4 only: `gcloud storage rm -r "gs://$PROJECT_ID-tfstate"` and redo step 2.                                                                                                                                                                                                                    |

## Teardown

This removes everything this guide made. Do it in this order: the budget lives on the billing account, not in the project, so deleting the project alone leaves the budget behind.

1. From `infra/prod`: `terraform destroy`. Expected plan: **6 to destroy** (later steps add theirs). The APIs stay turned on because the project is deleted next; the budget is deleted.
2. Check: `gcloud billing budgets list --billing-account="$BILLING_ACCOUNT_ID"` no longer lists `medi-prod monthly`.
3. `gcloud projects delete "$PROJECT_ID"`. This also deletes the state bucket and stops all billing for the project. Google keeps the project recoverable for 30 days (`gcloud projects undelete`); the ID can't be reused.
4. Check: `gcloud projects describe "$PROJECT_ID" --format="value(lifecycleState)"` prints `DELETE_REQUESTED`.
5. Remove your local copy of `infra/prod/terraform.tfvars` and `infra/prod/.terraform/`, and run `gcloud auth application-default revoke` if you no longer need the credentials.
