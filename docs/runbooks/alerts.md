# Runbook: alerts, restore and the spending stop

What each email from Google Cloud means and what to do. Everything here is done in a browser. Why it works this way: [ADR-0111](../architecture/adr/0111-alerts-backups-rollback-and-a-spending-stop.md).

In the [Google Cloud console](https://console.cloud.google.com), pick Medi's project at the top first.

The owner's page `/admin` shows, under Status, when the morning email, the forecast check and the video job last finished, whether they worked and how much of four daily caps is used ([what it says](../features/admin-status.md)). It doesn't show why a job failed: that is in the logs below.

## The site is down

1. Did the monthly bill reach the limit? If the budget email says so, go to [The spending stop](#the-spending-stop).
2. Did it start with a deploy? Go back: [A bad release](deploys.md#a-bad-release).
3. Otherwise read the errors: [Cloud Run](https://console.cloud.google.com/run), `medi-web`, **Logs**, severity **Error**.

## Server errors

Read the errors of `medi-api` or `medi-web`, as the email says, in the same place. A forecast source that is down ends on its own. Errors that began with a deploy: go back, then fix the commit.

## The morning email

[Cloud Run jobs](https://console.cloud.google.com/run/jobs), `medi-digest`: **History** lists the runs, and each run has its logs.

One failed run that a later run made up for needs nothing. To send what is missing, press **Execute**. Nobody gets a second email on the same day.

## Avalanche alerts

The email means one of two things, and names which:

- **"3 runs in a row failed":** the check for avalanche alerts failed for about an hour.
- **"No run has succeeded for 2 hours":** the check failed, or never started.

Either way some people may not have heard of a warning or high danger. The daily email still carries every area's danger.

**The spending stop also causes the second email,** because it pauses `medi-alerts`. If the site is offline for that reason, go to [The spending stop](#the-spending-stop). Otherwise, if no run started, open [Cloud Scheduler](https://console.cloud.google.com/cloudscheduler): **Resume** `medi-alerts` if it is paused, and check its last run status if it isn't.

For failed runs, [Cloud Run jobs](https://console.cloud.google.com/run/jobs), `medi-alerts`: open a failed run's logs. The lines with "alerts:" say what failed.

- **"could not read an avalanche forecast":** avalanche.org or Avalanche Canada doesn't answer. It ends on its own.
- **"could not read the weather warnings":** the National Weather Service or Environment Canada doesn't answer. It ends on its own.
- **"environment canada sent warnings with no colour level":** alerts still go out, but a rise from yellow to orange or red is not told. If every Canadian warning is logged this way, Environment Canada's field has another name than `risk_colour_en`: correct it in `apps/api/internal/providers/eccc/models.go`.
- **"could not read a saved forecast":** Firestore didn't answer, or the forecast it holds can't be used. The next forecast saved for the area replaces it.
- **"could not send":** Resend or a push server refused. Look at [Resend](https://resend.com/overview) for the emails.
- **"Nothing was sent":** a setting is missing or wrong, and the line names it. Run [Deploy](https://github.com/albernhagen/medi/actions/workflows/deploy-prod.yml), which ships the settings again.
- **No line from Medi at all:** the job still has the empty image it was made with. Run Deploy.

Nothing needs to be sent again: the next run, at 10 or 40 past the hour, tells what still holds. **Execute** runs it now, and nobody hears of the same thing twice.

To stop all alerts, pause `medi-alerts` in [Cloud Scheduler](https://console.cloud.google.com/cloudscheduler). The "No run has succeeded" email follows about 2 hours later. The same job collects the reported avalanches and field reports from CAIC and Avalanche Canada, so that stops too until you resume it. After 26 hours they show as out of date, and the older Canadian list (`GET /avalanche/reports`) and the AI summary's public reports go missing.

## Chris Tomer's video

[Cloud Run jobs](https://console.cloud.google.com/run/jobs), `medi-video-forecast`: open a failed run's logs. The line "video transcript not stored" gives the service and the status. Each [Terraform apply](https://github.com/albernhagen/medi/actions/workflows/terraform-apply.yml) run also shows how the last runs ended; **Run workflow** there changes nothing without your approval.

- **Gemini 402:** the prepaid balance is empty. Add funds in [AI Studio](https://aistudio.google.com/billing).
- **Gemini 401 or 403:** the key was refused. Make a new one, save it as the GitHub secret `GEMINI_API_KEY`, then run [Deploy](https://github.com/albernhagen/medi/actions/workflows/deploy-prod.yml).
- **"video summaries stopped":** the transcript is stored, but Claude or a place lookup failed. The next run writes what is missing.
- **Anything else** usually ends on its own. It tries a video at most 3 times a day and starts again the next day.

The rest of Medi works without it.

## Forecast records

[Cloud Run jobs](https://console.cloud.google.com/run/jobs), `medi-forecast-check`: open the failed run's logs. Each line "no forecast record for the point" gives the place and the error. Fix the cause, then press **Execute** the same day: saved forecasts are deleted after a day. Running it twice does no harm. The rest of Medi works without it.

## The spending stop

At $20 in a month, `medi-web` goes offline and the job schedules pause. About 2 hours later the [avalanche alerts](#avalanche-alerts) email also comes, which is expected. While `medi-alerts` is paused, no reported avalanches or field reports are collected ([what that shows](#avalanche-alerts)). Find what cost the money first: [Billing](https://console.cloud.google.com/billing), **Reports**, grouped by service.

If the month is still above the limit, raise the default of `spending_stop_usd` in `infra/prod/variables.tf` in a PR, merge it and approve the apply. Otherwise the next budget message stops the site again. Then turn it back on:

1. [Cloud Run](https://console.cloud.google.com/run), `medi-web`: edit the service's scaling, and change **Manual** to **Auto scaling**.
2. [Cloud Scheduler](https://console.cloud.google.com/cloudscheduler): select the three `medi-digest-*` jobs, `medi-video-forecast`, `medi-forecast-check`, `medi-benchmark` and `medi-alerts`, then **Resume**.
3. Deploys fail on purpose while the site is offline. Ship what was merged meanwhile: Actions, [Deploy](https://github.com/albernhagen/medi/actions/workflows/deploy-prod.yml), **Run workflow**.

The first requests can fail for about a minute.

**It checks itself.** Google sends the budget's status several times a day. Each time, the workflow asks Cloud Run whether it may change the site's scaling, without changing anything. If that fails, or hasn't happened for 23 hours, you get the email "the spending stop doesn't work": open `spending-stop` in [Workflows](https://console.cloud.google.com/workflows) and read the last failed execution. Each [Terraform apply](https://github.com/albernhagen/medi/actions/workflows/terraform-apply.yml) run also shows the last results. To look at any other time, press **Run workflow** there; it changes nothing without your approval.

## Restore the database

This is the one job that still needs commands. Run them in [Cloud Shell](https://console.cloud.google.com/?cloudshell=true), in the browser, with the project picked. Restore into a copy first. This changes nothing on the live site, so it is also the practice run:

```sh
gcloud firestore backups list --format="table(name,snapshotTime,state)"
gcloud firestore databases restore \
  --source-backup=<name from the list> --destination-database=restore-check
```

Look at `users` and `invites` in the copy, in the Firestore console. Then delete the copy:

```sh
gcloud firestore databases delete --database=restore-check
```

To bring the live database back, the app needs the data in `(default)`. That means deleting the live database, so everything written since the backup is lost and the site fails until it finishes. Only do it when the live data is already useless:

```sh
gcloud firestore databases update --database='(default)' --no-delete-protection
gcloud firestore databases delete --database='(default)'
# Google blocks the name for about 5 minutes after a delete
gcloud firestore databases restore \
  --source-backup=<name from the list> --destination-database='(default)'
```

Then turn protection and the backup schedule back on: Actions, [Terraform apply](https://github.com/albernhagen/medi/actions/workflows/terraform-apply.yml), **Run workflow**, and approve it.
