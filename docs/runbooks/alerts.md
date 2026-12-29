# Runbook: alerts, restore and the spending stop

What each email from Google Cloud means and what to do. Why it works this way: [ADR-0111](../architecture/adr/0111-alerts-backups-rollback-and-a-spending-stop.md). Set these first:

```sh
export PROJECT_ID=medi-prod-4821   # the real project ID
export REGION=us-central1
```

## The site is down

1. Did the monthly bill reach the limit? If the budget email says so, go to [The spending stop](#the-spending-stop).
2. Did it start with a deploy? Go back with the command in that run's summary ([deploys.md](deploys.md#a-bad-release)).
3. Otherwise read the web service's errors:

   ```sh
   gcloud logging read 'resource.type="cloud_run_revision" AND resource.labels.service_name="medi-web" AND severity>=ERROR' \
     --project "$PROJECT_ID" --limit 20 --freshness 1h --format="value(timestamp,textPayload,jsonPayload)"
   ```

## Server errors

The command above, with `medi-api` or `medi-web` as the email says. A forecast source that is down ends on its own. Errors that began with a deploy: go back, then fix the commit.

## The morning email

```sh
gcloud run jobs executions list --job medi-digest --project "$PROJECT_ID" --region "$REGION" --limit 10
gcloud logging read 'resource.type="cloud_run_job" AND resource.labels.job_name="medi-digest"' \
  --project "$PROJECT_ID" --limit 40 --freshness 1d --format="value(timestamp,textPayload,jsonPayload.msg)"
```

One failed run that a later run made up for needs nothing. To send what is missing, start it again; nobody gets a second email on the same day:

```sh
gcloud run jobs execute medi-digest --project "$PROJECT_ID" --region "$REGION" --wait
```

## The spending stop

At $20 in a month, `medi-web` goes offline and the digest schedules pause. Find what cost the money first: Billing, Reports, grouped by service. If the month is still above the limit, raise `spending_stop_usd` in `terraform.tfvars` and apply, or the next budget message stops the site again. Then turn it back on:

```sh
gcloud run services update medi-web --project "$PROJECT_ID" --region "$REGION" --scaling auto
for s in first middle last; do gcloud scheduler jobs resume "medi-digest-$s" --project "$PROJECT_ID" --location "$REGION"; done
```

The first requests can fail for about a minute. Deploys fail on purpose while the site is offline, so ship what was merged meanwhile: `gh workflow run deploy-prod.yml`.

**Check that it works, without stopping anything:** send it a bill under the limit. The newest run returns `under the limit`.

```sh
gcloud pubsub topics publish budget-status --project "$PROJECT_ID" --message '{"costAmount":1,"budgetAmount":10}'
gcloud workflows executions list spending-stop --project "$PROJECT_ID" --location "$REGION" --limit 1
```

## Restore the database

Restore into a copy first. This changes nothing on the live site, so it is also the practice run:

```sh
gcloud firestore backups list --project "$PROJECT_ID" --format="table(name,snapshotTime,state)"
gcloud firestore databases restore --project "$PROJECT_ID" \
  --source-backup=<name from the list> --destination-database=restore-check
```

Look at `users` and `invites` in the copy, in the Firestore console. Then delete the copy:

```sh
gcloud firestore databases delete --project "$PROJECT_ID" --database=restore-check
```

To bring the live database back, the app needs the data in `(default)`. That means deleting the live database, so everything written since the backup is lost and the site fails until it finishes. Only do it when the live data is already useless:

```sh
gcloud firestore databases update --project "$PROJECT_ID" --database='(default)' --no-delete-protection
gcloud firestore databases delete --project "$PROJECT_ID" --database='(default)'
# Google blocks the name for about 5 minutes after a delete
gcloud firestore databases restore --project "$PROJECT_ID" \
  --source-backup=<name from the list> --destination-database='(default)'
terraform -chdir=infra/prod plan   # turns protection and the backup schedule back on; then apply
```
