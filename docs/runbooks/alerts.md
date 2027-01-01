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
- **"could not read what the new video says for an area":** OpenStreetMap or Firestore didn't answer. The follow-up about Chris Tomer's video waits for the next check. It goes without that area only if it still can't be read 3 hours after the video's summaries were written.
- **"not every area's county was looked up"** (a warning, not a failed run): a check looks up at most 60 counties, in at most 90 seconds. The rest follow at the next checks, and each is looked up once. Nothing to do.
- **"named no state or country"** (a warning): OpenStreetMap answered without them. Medi asks again after an hour. For a point at sea this goes on, and nothing is to be done.
- **"could not keep an area's county"** (a warning): Firestore didn't take the county. The next check looks it up again.
- **"could not send":** Resend or a push server refused. Look at [Resend](https://resend.com/overview) for the emails.
- **"Nothing was sent":** a setting is missing or wrong, and the line names it. Run [Deploy](https://github.com/albernhagen/medi/actions/workflows/deploy-prod.yml), which ships the settings again.
- **No line from Medi at all:** the job still has the empty image it was made with. Run Deploy.

Nothing needs to be sent again: the next run, at 10 or 40 past the hour, tells what still holds. **Execute** runs it now, and nobody hears of the same thing twice.

To stop all alerts, pause `medi-alerts` in [Cloud Scheduler](https://console.cloud.google.com/cloudscheduler). The "No run has succeeded" email follows about 2 hours later.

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

At $20 in a month, `medi-web` goes offline and the job schedules pause. About 2 hours later the [avalanche alerts](#avalanche-alerts) email also comes, which is expected. Find what cost the money first: [Billing](https://console.cloud.google.com/billing), **Reports**, grouped by service.

If the month is still above the limit, raise the default of `spending_stop_usd` in `infra/prod/variables.tf` in a PR, merge it and approve the apply. Otherwise the next budget message stops the site again. Then turn it back on:

1. [Cloud Run](https://console.cloud.google.com/run), `medi-web`: edit the service's scaling, and change **Manual** to **Auto scaling**.
2. [Cloud Scheduler](https://console.cloud.google.com/cloudscheduler): select the three `medi-digest-*` jobs, `medi-video-forecast`, `medi-forecast-check`, `medi-benchmark` and `medi-alerts`, then **Resume**.
3. Deploys fail on purpose while the site is offline. Ship what was merged meanwhile: Actions, [Deploy](https://github.com/albernhagen/medi/actions/workflows/deploy-prod.yml), **Run workflow**.

The first requests can fail for about a minute.

**It checks itself.** Google sends the budget's status several times a day. Each time, the workflow asks Cloud Run whether it may change the site's scaling, without changing anything. If that fails, or hasn't happened for 23 hours, you get the email "the spending stop doesn't work": open `spending-stop` in [Workflows](https://console.cloud.google.com/workflows) and read the last failed execution. Each [Terraform apply](https://github.com/albernhagen/medi/actions/workflows/terraform-apply.yml) run also shows the last results. To look at any other time, press **Run workflow** there; it changes nothing without your approval.

## Restore the database

### Practice it

This shows that the newest backup works. It changes nothing on the live site. Each practice costs less than a cent.

1. Actions, [Practice a database restore](https://github.com/albernhagen/medi/actions/workflows/restore-practice.yml), **Run workflow**, on `main`.
2. Open the run, press **Review deployments** and approve `apply`.
3. Wait for it to finish. It can take up to 2 hours, and nobody has to watch. The run's page then says "The backup from … works" and how many `users` and `invites` the copy holds. `users` counts the people who have saved an area, so it can be lower than `invites`.

The run deletes the copy itself. Don't cancel it while it restores. Google may refuse to delete the copy until the restore is done, and GitHub stops a cancelled run after 5 minutes. So a cancelled run can leave the copy behind, with no message, holding all user data and costing money.

If a run was cancelled, wait for the restore to finish (up to 2 hours). Then run the workflow again, which deletes the old copy first, or delete the database `restore-practice` in [Firestore](https://console.cloud.google.com/firestore). Never delete `(default)`, which is the live one.

When the run fails, its page says why:

- **"no finished backup" or "no backup from the last 2 days":** the daily backup stopped. Run [Terraform apply](https://github.com/albernhagen/medi/actions/workflows/terraform-apply.yml), which puts the backup schedule back if it is gone, and practice again two days later.
- **"empty or incomplete":** the backup doesn't hold what it should. Compare the counts with the live `users` and `invites` in [Firestore](https://console.cloud.google.com/firestore).
- **"Google refused the restore":** wait 10 minutes and run it again. Google blocks the copy's name for a few minutes after the last one was deleted.
- **"could not be deleted":** the copy costs money until it is gone. Run the workflow again: it deletes an old copy first. If that fails too, open [Firestore](https://console.cloud.google.com/firestore), pick the database `restore-practice` and delete it there. Check the name first. Never delete `(default)`, which is the live one.
- **The sign-in step fails:** the account `medi-restore` isn't there yet. Approve the waiting Terraform apply first.

### Bring the live database back

This is the one job that still needs commands. Run them in [Cloud Shell](https://console.cloud.google.com/?cloudshell=true), in the browser, with the project picked.

The app needs the data in `(default)`. That means deleting the live database, so everything written since the backup is lost and the site fails until it finishes. Only do it when the live data is already useless.

1. List the backups. This changes nothing:

   ```sh
   gcloud firestore backups list --format="table(name,snapshotTime,state)"
   ```

2. Go on only if the list shows a `READY` backup from before the damage. Without one, stop here: step 4 deletes the live data for good.
3. Practice the backup only if it is the newest one and less than 2 days old: [run a practice](#practice-it), and go on only when the run says it works. A practice can't test an older backup. If yours is older, or the run says "no backup from the last 2 days", skip the practice and go on to step 4 with that backup.
4. Delete the live database and restore the backup in its place:

   ```sh
   gcloud firestore databases update --database='(default)' --no-delete-protection
   gcloud firestore databases delete --database='(default)'
   # Google blocks the name for about 5 minutes after a delete
   gcloud firestore databases restore \
     --source-backup=<name from the list> --destination-database='(default)'
   ```

Then turn protection and the backup schedule back on: Actions, [Terraform apply](https://github.com/albernhagen/medi/actions/workflows/terraform-apply.yml), **Run workflow**, and approve it.
