# Security: prod project and Terraform base

Covers the prod GCP project, its Terraform state, its billing budget and what runs in it (MEDI-193, MEDI-195, MEDI-197, MEDI-198, MEDI-201, [ADR-0085](../architecture/adr/0085-private-api-behind-the-web-service-and-own-dns-record.md), [ADR-0082](../architecture/adr/0082-prod-terraform-root-with-gcs-state-and-a-budget.md), [runbook](../runbooks/first-deploy.md)). Nothing runs until Andy follows the runbook.

## Entry points

| Entry point                         | Who can reach it                                                  | Authn/authz                                                                   | Note                                                                                                            |
| ----------------------------------- | ----------------------------------------------------------------- | ----------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| State bucket `<project-id>-tfstate` | Project owners only                                               | Google IAM; uniform bucket-level access, public access blocked                | Versioned; holds resource IDs and the billing account ID                                                        |
| `terraform apply` on `infra/prod`   | Andy, from his machine                                            | His own `gcloud` user credentials (application default)                       | No CI job or agent applies                                                                                      |
| `deploy-prod.yml` (GitHub Actions)  | Whatever merges to `main`, or a repo writer who runs it on `main` | Workload Identity Federation: this repo's ID, this workflow file, `main` only | Becomes `medi-deploy` with a token that lasts an hour at most; ships images, never applies Terraform (ADR-0110) |
| `medi-web` (Cloud Run)              | Anyone on the internet                                            | Google sign-in and the invite list, checked by the API on every call          | The only public service; one instance at most                                                                   |
| `medi-api` (Cloud Run)              | `medi-web`'s account only                                         | Cloud Run IAM (403 for anyone else), then the user's Firebase token           | Never grant `allUsers` or `allAuthenticatedUsers`                                                               |
| `medi-digest` (Cloud Run job)       | `medi-scheduler`'s account and project owners                     | Cloud Run IAM                                                                 | Sends at most one email a day to each invited person; no HTTP route starts it                                   |
| Firestore from a client             | Anyone with the project ID                                        | `firestore.rules` refuses every read and write                                | Medi's services use IAM instead                                                                                 |
| DNS record `medi.andybernhagen.com` | Whoever can edit the Cloudflare zone                              | Andy's Cloudflare account, or a token for the zone                            | Who controls it controls sign-in to Medi                                                                        |

## Credentials and settings

- Andy's application default credentials, from `gcloud auth application-default login`, on his machine only. They can change the project and the billing account's budgets.
- The billing account ID is set in the gitignored `infra/prod/terraform.tfvars` and is never committed. It isn't a secret on its own, but the repo is public, so it stays out.
- No service account or key is made for Terraform.
- Four runtime accounts, no keys: `medi-web` (invoke the API, read the Google client secret), `medi-api` (Firestore, Claude key, owner email), `medi-digest` (the same, plus read sign-in accounts and the Resend key) and `medi-scheduler` (start the digest job).
- One deploy account, `medi-deploy`, no key: push images, update the two services and the digest job, run as their three accounts, read the three `*-runtime-settings` secrets and the project's metrics. It can't change IAM. It has no direct grant on the app's secrets or Firestore, but it can run any image as the accounts that do, so it is as sensitive as they are. It can also start the digest job, which sends each person at most one email a day.
- One account for the spending stop, `medi-spending-stop`, no key: scale `medi-web` to zero, run as `medi-web` (Cloud Run asks for it on any update), pause Cloud Scheduler jobs.
- The alert address is in the gitignored `terraform.tfvars` and in Terraform state, never in the repo.
- Three `*-runtime-settings` secrets hold the services' settings, written by Terraform and so also in its state. They name the app's secrets but never hold their values.
- Four app secrets in Secret Manager: `medi-anthropic-api-key`, `medi-caic-owner-email`, `medi-resend-api-key` and `medi-google-client-secret`. Terraform makes them empty and Andy adds the values with `gcloud` from the clipboard, so no value is in the repo, `terraform.tfvars` or state.
- A Cloudflare token for Medi, in Andy's keychain only. It can edit the whole `andybernhagen.com` zone.

## Mitigations in place

- `.gitignore` covers `*.tfvars`, `*.tfstate`, `*.tfplan` and `.terraform/`; the runbook checks it with `git check-ignore` before writing the file.
- The budget is applied in the same first `apply` as the project's APIs, before any resource that costs money.
- Applying Terraform can't change or remove the running image, and the services no longer depend on a value in `terraform.tfvars` to exist.
- State versioning lets a bad state write be rolled back.
- Plan-only tests in `infra/prod/tests` and `infra/dns/tests` fail when the API becomes public, a service may pass one instance, a secret gets another reader, or the DNS record is proxied or not Medi's.
- The database is protected from deletion.

## Open risks

| ID            | Risk                                                                                                                                                                                                                                          | Likelihood | Status    | Owner | Next step                                                                                                                    |
| ------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------- | --------- | ----- | ---------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-193    | The bill can pass $20 before the spending stop acts, because Google reports costs hours late. Claude's and Resend's bills are outside it                                                                                                      | low        | mitigated | Andy  | The site goes offline at $20 a month (ADR-0111); instance limits and the Claude account's own $5 limit bound the rest        |
| R-MEDI-193-2  | Terraform runs on Andy's broad user credentials, so a mistaken plan can change anything in the project or the billing account's budgets                                                                                                       | low        | open      | Andy  | Read the expected plan count before every apply (runbook); revisit with a scoped service account if CI ever applies          |
| R-MEDI-201    | Medi's Cloudflare token can change any record in the shared zone, andy-intelligence's included. A leak or a wrong plan could take over either site                                                                                            | low        | open      | Andy  | Token expires, stays in the keychain and is unset after each apply; the runbook stops on any plan but 1 to add               |
| R-MEDI-195    | `roles/datastore.user` covers the whole database, so a flaw in the API reaches every user's areas and the invite list                                                                                                                         | low        | open      | Andy  | Accept: Firestore IAM has no narrower grant per collection; the API checks the owner of every area                           |
| R-MEDI-198    | A bad write or delete loses up to a day of saved areas and invites                                                                                                                                                                            | low        | mitigated | Andy  | Daily backups kept 7 days; practice one restore (docs/runbooks/alerts.md)                                                    |
| R-MEDI-STOP   | `medi-spending-stop` can take the site offline. Whoever can publish to the `budget-status` topic can trigger it                                                                                                                               | low        | accepted  | Andy  | Only Google's billing account and project owners can publish                                                                 |
| R-MEDI-DEPLOY | Code merged to `main` runs in prod with no person in between, as accounts that can read the app's secrets and the database. `medi-deploy` can do the same by deploying an image. A bad or hostile merge, or a taken-over action, reaches them | low        | open      | Andy  | Accept: required checks and two agent reviews gate `main`, actions are pinned to commits, CI and infra changes wait for Andy |
