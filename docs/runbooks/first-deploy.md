# Runbook: first deploy

This guide takes Medi from an empty Google Cloud account to a running prod project, one step at a time. The $10 monthly budget goes in first, before anything that can cost money. Why it is set up this way: [ADR-0082](../architecture/adr/0082-prod-terraform-root-with-gcs-state-and-a-budget.md). Risks: [docs/security/prod-infra.md](../security/prod-infra.md).

Andy runs every step by hand. Agents write the Terraform and this page, but never run `terraform apply`.

## What you end up with

- A GCP project for prod (for example `medi-prod-4821`), with billing linked. Region `us-central1`.
- A Cloud Storage bucket `<project-id>-tfstate` that holds the Terraform state, with versioning on.
- The site at https://medi.andybernhagen.com, for the Google accounts you invite, and a daily email.
- A Terraform root, `infra/prod`, that manages the project's APIs and a billing budget: $10 a month, with email alerts at 50%, 90% and 100% of it.

The budget sends alerts. At $20 in a month the site goes offline until you turn it back on (R-MEDI-193 in [prod-infra.md](../security/prod-infra.md)).

## Before you start

| Need                                                | Check                                                                                                           |
| --------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| A Google account with a billing account             | `gcloud billing accounts list` shows one with `OPEN: True`. Its currency must be USD, or the budget step fails. |
| Billing Account Administrator role on it            | You made the billing account, or its admin granted the role. Budgets need it.                                   |
| `gcloud` CLI                                        | `gcloud version`                                                                                                |
| Terraform, the version in `.terraform-version`      | `terraform version`. `tenv tf install` reads the file and installs it.                                          |
| Docker with buildx, and Go                          | `docker buildx version`, `go version`                                                                           |
| Access to Cloudflare, Resend and the Claude Console | You can open all three                                                                                          |
| A clean checkout of `main`                          | `git status` says nothing to commit.                                                                            |

Set these in your shell for the rest of the guide. Pick a project ID that is free worldwide: 6 to 30 characters, lowercase letters, digits and hyphens, starting with a letter.

```sh
export PROJECT_ID=medi-prod-4821          # your choice
export BILLING_ACCOUNT_ID=XXXXXX-XXXXXX-XXXXXX  # from gcloud billing accounts list
export REGION=us-central1
```

Keep the billing account ID out of the repo, issues and PRs. It goes only in your shell and in the gitignored `terraform.tfvars`.

## Costs

| Item                         | Cost                                                                                                                               |
| ---------------------------- | ---------------------------------------------------------------------------------------------------------------------------------- |
| Project, APIs, budget        | Free                                                                                                                               |
| State bucket                 | Under 1 MB of Standard storage in `us-central1`; inside the free tier (5 GB a month), so $0                                        |
| Cloud Run (web, API, digest) | $0 at this size: both services scale to zero, stop at one instance and fit the free tier                                           |
| Firestore                    | $0: inside the free tier (1 GiB, 50,000 reads and 20,000 writes a day)                                                             |
| Image registry               | Free up to 0.5 GB, then $0.10 per GB a month; the newest 10 of each image are kept                                                 |
| Secrets                      | 7 secrets with one version each: free up to 6 versions, then $0.06 a month each                                                    |
| Cloud Scheduler              | 3 schedules. 3 are free per billing account, then $0.10 a month each: at most $0.30                                                |
| Claude                       | At most about $4.98 for 30 days, $5.15 for 31: 40 calls a day on claude-haiku-5-5. The account's $5 limit stops anything past that |
| Resend, DNS, certificate     | $0                                                                                                                                 |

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

Fill in `project_id` and `billing_account_id` with the values from your shell, and `alert_email` with the address alerts should go to. Leave `region` as `us-central1`.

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

Expected plan: **107 to add, 0 to change, 0 to destroy**. Both services and the digest job start with a placeholder image; the first deploy (step 8) replaces it. None of them costs money while it is empty. Any other count, or anything to change or destroy, means stop and find out why before you apply.

```sh
terraform apply base.tfplan
rm base.tfplan
```

`infra/prod/.terraform.lock.hcl` is committed and pins the provider. If `git status` shows that `init` changed it, stop and find out why. Never commit `terraform.tfvars`, `*.tfplan` or `.terraform/` (all gitignored).

Check:

```sh
terraform plan
```

It ends with `No changes. Your infrastructure matches the configuration.` If the apply stopped with `API has not been used in project ... or it is disabled`, a new API was still turning on: wait two minutes, then plan and apply again.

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

## Step 6: what is ready now

Step 4 also made everything the site needs before it can run: the database with its rules, the image registry, the accounts and the empty secrets. Nothing is running yet. Check that the database refuses a client that isn't Medi:

```sh
curl -s -o /dev/null -w '%{http_code}\n' \
  "https://firestore.googleapis.com/v1/projects/$PROJECT_ID/databases/(default)/documents/invites"
```

It prints `403`.

## Step 7: fill the secrets

Each value goes from your clipboard straight into Secret Manager. It never touches the repo, `terraform.tfvars`, Terraform state or your shell history. On Linux, use `xclip -o -selection clipboard` or `wl-paste` in place of `pbpaste`.

1. **Claude key and spend limit.** In the [Claude Console](https://platform.claude.com), open Settings, then Limits, and set a monthly spend limit of $5. Then create an API key named `medi-prod`, copy it, and run:

   ```sh
   pbpaste | tr -d '\r\n' | gcloud secrets versions add medi-anthropic-api-key --data-file=-
   ```

2. **Owner email.** Copy the address of the Google account you will sign in with. At first only that account sees CAIC's full Regional Discussion (to add others later, use the switch on the Admin page: [caic-readers.md](caic-readers.md)). Then run:

   ```sh
   pbpaste | tr -d '\r\n' | gcloud secrets versions add medi-caic-owner-email --data-file=-
   ```

3. Clear the clipboard: `pbcopy </dev/null`.

The Google client secret comes in step 10 and the Resend key in step 12. The first deploy makes the phone notification key itself.

Check that each has one enabled version. This doesn't show the values:

```sh
for s in medi-anthropic-api-key medi-caic-owner-email; do
  gcloud secrets versions list "$s" --format="value(name,state)"
done
```

To change a value later, add a new version the same way, then deploy again (see [Deploy a new version](#deploy-a-new-version)): a running service keeps the value it started with.

## Step 8: turn on deploys

```sh
infra/prod/connect-deploys.sh   # from the repo root
```

It tells GitHub where to deploy and starts the first one. From then on every merge to `main` deploys itself: see [deploys.md](deploys.md). Go on when the run is green.

Check that the API refuses strangers and the web service answers:

```sh
curl -s -o /dev/null -w 'api %{http_code}\n' "$(terraform output -raw api_url)/health"     # api 403
curl -s -o /dev/null -w 'web %{http_code}\n' "$(terraform output -raw web_url)/sign-in"    # web 200
gcloud run services describe medi-api --region "$REGION" \
  --format="value(status.conditions[0].status,spec.template.metadata.annotations['autoscaling.knative.dev/maxScale'])"   # True 1
```

## Step 9: serve it at medi.andybernhagen.com

The zone `andybernhagen.com` is on Cloudflare and shared with andy-intelligence, which manages its own records. Medi manages one record, from its own Terraform root `infra/dns` with its own state ([ADR-0085](../architecture/adr/0085-private-api-behind-the-web-service-and-own-dns-record.md)).

1. **Domain ownership.** `gcloud domains list-user-verified` must list `andybernhagen.com`. If it doesn't, you are on a different Google account from the one that verified it for andy-intelligence: run `gcloud domains verify andybernhagen.com` and press Verify with this account. If Search Console asks for a new TXT record, add it by hand in Cloudflare, next to the existing one.
2. **No record yet.** `dig +short medi.andybernhagen.com CNAME` prints nothing. If it prints something, find out what made it before you go on. `dig +short CAA andybernhagen.com` prints nothing, or includes `pki.goog`.
3. **A Cloudflare token for Medi only.** Cloudflare, My Profile, API Tokens, Create Token, template Edit zone DNS, Zone Resources: Include, Specific zone, `andybernhagen.com`. Set an expiry. Name it `medi-dns`. Keep it in the macOS keychain, never in a file:

   ```sh
   security add-generic-password -a "$USER" -s cloudflare-dns-medi -w   # paste the token at the prompt
   ```

   Cloudflare can't limit a token to one record, so this one can edit the whole zone. Read the plan below before you apply it.

4. **Map the domain.** Set `map_custom_domain = true` in `infra/prod/terraform.tfvars`, then from `infra/prod`:

   ```sh
   terraform plan -out=map.tfplan    # expect: 1 to add, 0 to change, 0 to destroy
   terraform apply map.tfplan && rm map.tfplan
   ```

   `Caller is not authorized to administer the domain` means item 1 isn't done for the account Terraform uses.

5. **Add the record.** From `infra/dns`:

   ```sh
   cp terraform.tfvars.example terraform.tfvars   # set zone_id: Cloudflare, andybernhagen.com, Overview, API, Zone ID
   git check-ignore -v terraform.tfvars           # must print the *.tfvars line
   export CLOUDFLARE_API_TOKEN=$(security find-generic-password -s cloudflare-dns-medi -w)
   terraform init -backend-config="bucket=$PROJECT_ID-tfstate" -backend-config="prefix=dns"
   terraform plan -out=dns.tfplan    # expect: 1 to add, 0 to change, 0 to destroy
   ```

   The one resource is `cloudflare_dns_record.medi`. On any other plan, stop: another count means it would touch a record that isn't Medi's.

   ```sh
   terraform apply dns.tfplan && rm dns.tfplan
   unset CLOUDFLARE_API_TOKEN
   ```

6. **Wait for the certificate**, usually about 15 minutes, up to 24 hours. Ready when this prints `200` with no TLS error:

   ```sh
   curl -s -o /dev/null -w '%{http_code}\n' https://medi.andybernhagen.com/sign-in
   ```

Never turn on Cloudflare's proxy (orange cloud) for this record: Google can't issue or renew the certificate behind it.

## Step 10: turn on Google sign-in

The web app must know real Google sign-in first. Until this prints `ready` on `main`, stop here:

```sh
grep -rq MEDI_GOOGLE_CLIENTSECRET apps/web/app apps/web/lib && echo ready
```

1. **Add Firebase to the project.** In the [Firebase console](https://console.firebase.google.com), choose to add Firebase to an existing Google Cloud project, pick yours, and turn Google Analytics off.
2. **Turn on Google.** Authentication, Get started, Sign-in method, Google, Enable. Pick a support email and save. Turn on no other provider.
3. **Allow the domain.** Authentication, Settings, Authorized domains, add `medi.andybernhagen.com`.
4. **Set the return address.** In the Google Cloud console, open Google Auth Platform, Clients, and open the web client Firebase made (`Web client (auto created by Google Service)`). Under Authorized redirect URIs add exactly:

   ```text
   https://medi.andybernhagen.com/sign-in/callback
   ```

   On the Audience page, set the user type to External and publish the app, or only listed test users can sign in. Medi asks only for the email address, so Google needs no review.

5. **Store the client secret.** Copy the client secret from the same page, then:

   ```sh
   pbpaste | tr -d '\r\n' | gcloud secrets versions add medi-google-client-secret --data-file=-
   pbcopy </dev/null
   ```

6. **Set the two public values** in `infra/prod/terraform.tfvars`: `google_client_id` from the client's page, and `firebase_api_key` from the Firebase console (Project settings, General, Web API Key). Neither is a secret. Then from `infra/prod`:

   ```sh
   terraform plan -out=signin.tfplan    # only medi-web-runtime-settings changes
   terraform apply signin.tfplan && rm signin.tfplan
   gh workflow run deploy-prod.yml
   ```

7. **Check that sessions can renew.** People stay signed in through Google's Token Service API ([ADR-0223](../architecture/adr/0223-session-renewal-with-a-refresh-cookie.md)), which adding Firebase normally turns on:

   ```sh
   gcloud services list --enabled --filter=config.name=securetoken.googleapis.com   # one line
   ```

   No line: run `gcloud services enable securetoken.googleapis.com`. If the Firebase web API key is restricted to some APIs (Google Cloud console, Credentials), Token Service API must be one of them. Without either, everyone is signed out after an hour, and the web logs say `session renewal answered 403`.

## Step 11: invite people

The list is in Firestore, and only you can change it. Add yourself first, from `apps/api`. After that, invite people on the site: open Areas, then "Admin" ([invites](../features/invites.md)). The link shows for `owner_email` in `terraform.tfvars`, or `alert_email` when that is empty.

```sh
export GOOGLE_OAUTH_ACCESS_TOKEN=$(gcloud auth print-access-token)   # lasts an hour
go run ./cmd/invite -project "$PROJECT_ID" add friend@example.com
go run ./cmd/invite -project "$PROJECT_ID" list
go run ./cmd/invite -project "$PROJECT_ID" remove friend@example.com
unset GOOGLE_OAUTH_ACCESS_TOKEN
```

Invite yourself first. Use the address of the Google account each person signs in with. People you invite on the site get a welcome email once step 12 has set a sender. The command sends none.

Check:

- Signed in with your invited account, you see your areas page. Save an area and reload: it is still there, so the API writes to and reads from the live database.
- Signed in with a Google account you did not invite, you see the message that it isn't invited.

## Step 12: start the daily email

The job runs `/app/digest` from the api image. Check that the image you run has it, built with the prod settings. Until the code for that is on `main`, stop here: the site works without the email.

```sh
grep -q /app/digest apps/api/Dockerfile && grep -rq MEDI_RESEND_APIKEY apps/api --include='*.go' && echo ready
```

Every merge deploys, so the running image has it too.

1. **Resend key.** In Resend (the account andy-intelligence uses), open Domains and note the verified domain. Create an API key named `medi-prod` with **Sending access** only, limited to that domain. Copy it, then:

   ```sh
   pbpaste | tr -d '\r\n' | gcloud secrets versions add medi-resend-api-key --data-file=-
   pbcopy </dev/null
   ```

2. **The sender.** In `infra/prod/terraform.tfvars` set `digest_from`, for example `"Medi <digest@YOUR-VERIFIED-DOMAIN>"`. Then from `infra/prod`:

   ```sh
   terraform plan -out=digest.tfplan    # only medi-digest-runtime-settings and medi-api-runtime-settings change
   terraform apply digest.tfplan && rm digest.tfplan
   gh workflow run deploy-prod.yml      # wait until it is green
   ```

3. **One run by hand.** It sends today's digest to every invited person with a saved area. If you invited friends in step 11, tell them first, or do this step before you invite them:

   ```sh
   gcloud run jobs execute medi-digest --region "$REGION" --wait
   gcloud logging read 'resource.type="cloud_run_job" AND resource.labels.job_name="medi-digest"' \
     --limit 20 --format="value(timestamp,textPayload,jsonPayload.msg)"
   ```

   The email arrives from Medi. In Gmail, Show original says `SPF: PASS` and `DKIM: PASS`. Its links open https://medi.andybernhagen.com.

4. **The schedule.** Set `digest_schedule_enabled = true` and apply again. Expect **3 to add, 0 to change, 0 to destroy**: starts every 15 minutes from 05:30 to 07:30 Denver time. Each person gets at most one email a day.

## Deploy a new version

Merge to `main`. To deploy without a merge, for example after changing a secret: `gh workflow run deploy-prod.yml`. More in [deploys.md](deploys.md).

## Rollback

Undo the last step that went wrong. Nothing here deletes data that later steps depend on.

| What went wrong                                      | Undo                                                                                                                                                                                                                                                                                                      |
| ---------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A Terraform change you don't want (step 4 or later)  | Revert its commit on `main`, then `terraform plan` (check it shows only the reverse of the change) and `terraform apply`.                                                                                                                                                                                 |
| `apply` stopped part way                             | Run `terraform plan` again. It shows what is left; fix the cause and apply. Don't edit the state by hand.                                                                                                                                                                                                 |
| `Error acquiring the state lock` after a crash       | Make sure no other `terraform` is running, then `terraform force-unlock <LOCK_ID>` with the ID from the error.                                                                                                                                                                                            |
| A bad version of the site (step 8 or later)          | See [A bad release](deploys.md#a-bad-release).                                                                                                                                                                                                                                                            |
| The digest sends something wrong (step 12)           | Set `digest_schedule_enabled = false` and apply: 3 to destroy, the schedules only.                                                                                                                                                                                                                        |
| A leaked key (steps 7, 10 and 12)                    | Revoke it where it was made (Claude Console, Google Cloud, Resend or Cloudflare), add a new version to its secret, and deploy again.                                                                                                                                                                      |
| The site must go offline now                         | `gcloud run services update medi-web --region "$REGION" --invoker-iam-check`. Everyone then gets a 403. The next apply opens it again. Deploys fail until it is open: [how to ship a fix](deploys.md#ship-a-fix-while-the-site-is-offline).                                                               |
| The domain (step 9)                                  | From `infra/dns`: `terraform destroy`, 1 to destroy. That removes only Medi's record. Then set `map_custom_domain = false` and apply `infra/prod`: 1 to destroy.                                                                                                                                          |
| The state file is damaged or wrong                   | List its versions with `gcloud storage ls -a "gs://$PROJECT_ID-tfstate/prod/default.tfstate"`, then copy the last good one back over it: `gcloud storage cp "gs://$PROJECT_ID-tfstate/prod/default.tfstate#<GENERATION>" "gs://$PROJECT_ID-tfstate/prod/default.tfstate"`. Run `terraform plan` to check. |
| Wrong billing account linked (step 1)                | `gcloud billing projects link "$PROJECT_ID" --billing-account=<right ID>`.                                                                                                                                                                                                                                |
| The bucket was made with the wrong settings (step 2) | Before step 4 only: `gcloud storage rm -r "gs://$PROJECT_ID-tfstate"` and redo step 2.                                                                                                                                                                                                                    |

## Teardown

This removes everything this guide made. Do it in this order: the budget lives on the billing account, not in the project, so deleting the project alone leaves the budget behind.

1. From `infra/dns`: `terraform destroy`, 1 to destroy (needs the Cloudflare token from step 9). Then from `infra/prod`: `terraform destroy`, 107 to destroy, plus what steps 9 to 12 added. The APIs stay turned on and the database is left in place, because the project is deleted next; the budget is deleted.
2. Check: `gcloud billing budgets list --billing-account="$BILLING_ACCOUNT_ID"` no longer lists `medi-prod monthly`.
3. `gcloud projects delete "$PROJECT_ID"`. This also deletes the state bucket and stops all billing for the project. Google keeps the project recoverable for 30 days (`gcloud projects undelete`); the ID can't be reused.
4. Check: `gcloud projects describe "$PROJECT_ID" --format="value(lifecycleState)"` prints `DELETE_REQUESTED`.
5. Revoke the Claude, Resend and Cloudflare keys made for Medi. Remove your local copies of `infra/prod/terraform.tfvars`, `infra/dns/terraform.tfvars`, `infra/dns/.terraform/` and `infra/prod/.terraform/`, and run `gcloud auth application-default revoke` if you no longer need the credentials.
