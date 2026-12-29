# Runbook: deploys

A merge to `main` that changes the app goes live on its own, in about 10 minutes, and the run watches it for 10 more. Nobody runs anything. Why it works this way: [ADR-0110](../architecture/adr/0110-deploy-from-github-actions-and-terraform-never-picks-the-image.md).

Watch it under Actions, [Deploy](https://github.com/albernhagen/medi/actions/workflows/deploy-prod.yml). Each run's summary names the old and new revisions.

## Turn it on (once)

On an up-to-date `main`, first add `alert_email = "you@example.com"` to `infra/prod/terraform.tfvars`. Then, from `infra/prod`:

```sh
./connect-plan.sh                    # copies terraform.tfvars to a GitHub secret
terraform plan -out=deploys.tfplan   # expect: 52 to add, 2 to change, 0 to destroy
terraform apply deploys.tfplan && rm deploys.tfplan
./connect-deploys.sh
```

That count covers deploys, alerts, backups, the spending stop, plans on PRs and the saved forecasts' expiry, all in one apply. The two changes are the image registry and the budget.

The plan also says the services, the job and two grants "moved": they only lose a `[0]` in their name. If it wants to destroy anything, or to change a Cloud Run service or job, stop. A leftover `image_tag` in `terraform.tfvars` gives a warning: delete the line.

`connect-deploys.sh` gives GitHub the project's names and starts the first deploy. If that run fails at the Google sign-in step, Google hasn't caught up with the new permissions yet: wait five minutes and re-run it.

## See the plan on a PR

A PR into `main` that changes `infra/prod` or `infra/modules` shows the counts and the resources that would change: open its **Terraform plan** check. It compares with the last apply, not with what is live, so still read your own plan before you apply. A PR that also changes a workflow can't be planned there.

It plans with GitHub's copy of `terraform.tfvars`, so run `infra/prod/connect-plan.sh` again whenever you change that file. Why it works this way: [ADR-0112](../architecture/adr/0112-show-the-terraform-plan-on-prs.md).

## Change a setting

Edit the locals in `infra/prod/services.tf` or `digest.tf` and merge. Then apply, and ship it:

```sh
gh workflow run deploy-prod.yml
```

A new version of a secret needs only that last command. Don't change settings in the Google Cloud console: the next deploy overwrites them.

## A bad release

A release that doesn't start or answer never gets traffic. One that starts but answers with many server errors in its first 10 minutes goes back on its own, and the run turns red: go to step 2. For anything else:

1. **Go back now.** Run the rollback command from the deploy run's summary. It moves traffic to the previous revision in seconds.
2. **Then revert the commit on `main`.** The next deploy always ships `main`, so without the revert it brings the problem back.

The digest job has no revisions. The revert's deploy fixes it; to stop it sooner, pause its three schedules in Cloud Scheduler.
