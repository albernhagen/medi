# Runbook: deploys

A merge to `main` that changes the app goes live on its own, in about 10 minutes, and the run watches it for 10 more. Nobody runs anything. Why it works this way: [ADR-0110](../architecture/adr/0110-deploy-from-github-actions-and-terraform-never-picks-the-image.md).

Watch it under Actions, [Deploy](https://github.com/albernhagen/medi/actions/workflows/deploy-prod.yml). Each run's summary names the old and new revisions.

## Change the infrastructure

1. Approve the plan, if the PR changes a file under `infra/`. Its **Terraform plan** run waits for you at the `plan-approval` job. Read the PR's `infra/` changes first: the plan runs that code, which can read the Terraform state and your settings. Then open the run from the PR's checks, press **Review deployments**, tick `plan-approval` and press **Approve and deploy**. This deploys nothing. **Reject** means no plan. A new commit cancels the older run, and the new one asks again. A PR that changes only `firestore.rules` doesn't wait.
2. Read the plan, then merge the PR. The **Terraform plan** run's summary shows the counts and the resources that would change, compared with the last apply. A PR that also changes a workflow can't be planned there.
3. GitHub emails you that [Terraform apply](https://github.com/albernhagen/medi/actions/workflows/terraform-apply.yml) waits for you. The run's summary shows the plan against what is live. Press **Review deployments**, then **Approve and deploy**, or **Reject**. If a deploy is running, the apply waits for that one: usually under 25 minutes, 80 at most. Later deploys wait for the apply, 25 minutes at most. The step "Wait for a running deploy" shows which one it waits for.

A plan that destroys something you didn't expect, or changes a Cloud Run service or job: reject it.

An open approval holds back later applies, so reject one you don't want. Why it works this way: [ADR-0124](../architecture/adr/0124-apply-terraform-from-github-after-andys-approval.md), [ADR-0280](../architecture/adr/0280-an-approved-apply-survives-merges-that-keep-its-plan.md), [ADR-0112](../architecture/adr/0112-show-the-terraform-plan-on-prs.md), [ADR-0255](../architecture/adr/0255-approve-a-terraform-plan-on-infra-prs.md).

### When you have to approve again

The approved run applies the newest `main`, and only if that gives the plan you approved. Merges that leave the plan the same don't cost your approval: app changes, comments, tidied code. A deploy doesn't either.

You have to approve again when:

- **A newer merge changes the plan,** even by one value.
- **Something was changed in Google Cloud, or in the `TFVARS` secret,** and that changes the plan.
- **The plan holds something Terraform can't show before it applies,** such as a setting made from a new resource's ID, and any infrastructure file changed since, comments in `firestore.rules` aside.

The run then stops, applies nothing and says so. Approve the newest [Terraform apply](https://github.com/albernhagen/medi/actions/workflows/terraform-apply.yml) run. If none is waiting, start one with **Run workflow**. Don't run the old one again: it can't apply anything but the plan it first showed.

If every run is refused though nothing changed, the `TFVARS` secrets of the environments `plan` and `apply` differ. Paste the same text into both.

### Set up the plan approval (once)

1. Open Settings, [Environments](https://github.com/albernhagen/medi/settings/environments).
2. Press **New environment**, name it `plan-approval` and press **Configure environment**. If it is already listed, open it instead: GitHub makes it on the first run that names it.
3. Tick **Required reviewers** and add yourself (`albernhagen`), nobody else.
4. Leave **Prevent self-review** off.
5. Press **Save protection rules**. Add no secrets or variables.

Until this is done, a PR that changes `infra/` gets no plan.

## Change a setting

- **Most settings** are in `infra/prod/services.tf`, `digest.tf`, `video-forecast.tf`, `forecastcheck.tf`, `benchmark.tf`, `alertcheck.tf` or a default in `variables.tf`. Merge the change and approve the apply. A deploy then ships it on its own.
- **A private setting,** such as the alert address, is in the secret `TFVARS`. GitHub never shows a secret again, so keep your own copy of `terraform.tfvars`. Paste the whole new text into both environments, `plan` and `apply`, under Settings, [Environments](https://github.com/albernhagen/medi/settings/environments). Then run Terraform apply from Actions and approve it.
- **A new value for an app secret,** such as the Claude key: add a version in [Secret Manager](https://console.cloud.google.com/security/secret-manager), then run [Deploy](https://github.com/albernhagen/medi/actions/workflows/deploy-prod.yml) from Actions.

- **A new key for phone notifications** signs every device out of them, so first read [replace-push-key.md](replace-push-key.md).
- **A new Gemini key:** save it as the repository secret `GEMINI_API_KEY` under Settings, [Actions secrets](https://github.com/albernhagen/medi/settings/secrets/actions), then run Deploy from Actions.

Don't change settings in the Google Cloud console: the next deploy overwrites them.

## A bad release

A release that doesn't start or answer never gets traffic. One that starts but answers with many server errors in its first 10 minutes goes back on its own, and the run turns red: go to step 2.

**Don't put the API back to a version from before [#817](https://github.com/albernhagen/medi/pull/817), and don't revert that pull request.** It made the places people save private (MEDI-842). The API before it shares them: when it next reads such a place, it offers the point to every user. For a problem that #817 itself brought, merge a fix instead. If Medi can't stay up until then, take the site offline: the row "The site must go offline now" in [first-deploy.md](first-deploy.md#rollback). The fix can't ship while it is offline: [open it first](#ship-a-fix-while-the-site-is-offline). If the API did go back to before #817, by hand or on its own, follow [the steps below](#the-api-went-back-to-before-817).

For anything else:

1. **Go back now.** In [Cloud Run](https://console.cloud.google.com/run), open the service, then **Revisions**, **Manage traffic**, and give the previous revision 100%. That takes seconds. The deploy run's summary names it.
2. **Then revert the commit on `main`.** The next deploy always ships `main`, so without the revert it brings the problem back.

The five jobs have no revisions. The revert's deploy fixes them; to stop one sooner, pause its schedules in Cloud Scheduler.

### Ship a fix while the site is offline

A deploy checks from outside that `medi-web` answers. Offline, it answers 403, so the deploy fails and puts the API back to the revision it had before. Open the site first:

1. Get the fix ready to merge: every check on its pull request has passed.
2. Open the site: `gcloud run services update medi-web --region "$REGION" --no-invoker-iam-check`. `REGION` is the region you chose in [first-deploy.md](first-deploy.md). People reach the broken version until the fix is live, about 10 minutes.
3. Merge the fix right away. If it is already merged and its deploy failed, run [Deploy](https://github.com/albernhagen/medi/actions/workflows/deploy-prod.yml) from Actions instead.
4. Check that the run is green. If it is red, take the site offline again and start over with a new fix.

### The API went back to before #817

The old API writes a shared place, a document in the database collection `places`, at the point of each private place it reads. Delete those documents. Nobody's saved areas are lost: each keeps its own name and point, and the new API never reads `places`.

1. **Get the API forward first,** or the old one makes more. If a revision of `medi-api` from after #817 works well enough, give it 100% in **Manage traffic**. Otherwise merge a fix and wait until its deploy has succeeded. If the fix takes more than an hour to write, take the site offline as above, then [open it to ship the fix](#ship-a-fix-while-the-site-is-offline). While it is open, the old API can share more places. Step 3 finds those too, so do steps 2 to 5 only once the new API has 100% of the traffic.
2. Open [Firestore](https://console.cloud.google.com/firestore), pick Medi's project, then the `(default)` database and the `places` collection.
3. Filter the collection: field `createdAt`, condition greater than, type timestamp, value the time #817 was merged, which its page on GitHub shows. The new API never adds a document here, so the old one made everything the filter finds.
4. Delete each document the filter finds. This can't be undone. Leave the older ones.
5. Check: reload the filter. It must find nothing. If it finds a document, the old API still has traffic: go back to step 1.

## Connect GitHub (once)

`infra/prod/connect-apply.sh` is the last command to run on a laptop. It stores the settings in GitHub, sets up the approval, shows a last Terraform plan and applies it when you type `yes`. It is safe to run again.
