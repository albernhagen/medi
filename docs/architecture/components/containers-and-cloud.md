# Containers and cloud

How the apps are packaged, run locally and deployed.

## Containers and the local stack

Each app builds into its own container image (`apps/<name>/Dockerfile`), and `compose.yaml` at the repo root runs `api` and `web` together locally, with `web` waiting for the API's `GET /health` to pass ([ADR-0018](../adr/0018-container-images.md)).

The same file starts two local-only tools from pinned third-party images: `firebase-emulators` (Firebase Auth and Firestore, project `demo-medi`, UI on port 4000) and `mailpit` (SMTP on 1025, inbox UI on 8025), so later sign-in, data and email work locally without a cloud project ([ADR-0034](../adr/0034-local-firebase-emulators-and-mailpit.md)).

`compose.mock.yaml`, used on top of it, adds two test tools in one image of their own (`apps/api/cmd/mockproviders/Dockerfile`): `mockproviders`, a proxy that answers for every outside service with made-up data, and `mockseed`, which adds test accounts, areas and a [made-up season](../../features/mock-season.md) of stored history to the emulators. The `api` and `digest-cron` containers run their normal image and reach the proxy through `HTTPS_PROXY` ([ADR-0285](../adr/0285-mock-data-comes-from-a-proxy.md)).

## Prod project

The cloud side is one prod GCP project in `us-central1`, set up by hand from [docs/runbooks/first-deploy.md](../../runbooks/first-deploy.md) with a $10 monthly budget that sends alerts ([ADR-0082](../adr/0082-prod-terraform-root-with-gcs-state-and-a-budget.md)).

The Terraform root `infra/prod` holds everything in it: the public web service, the private API that only the web service's account may call, the digest as a Cloud Run job started by Cloud Scheduler, the Firestore database with `firestore.rules`, empty secrets, the image registry and the domain mapping. `infra/dns` holds Medi's one Cloudflare record, `medi.andybernhagen.com` ([ADR-0085](../adr/0085-private-api-behind-the-web-service-and-own-dns-record.md)).

State lives in the bucket `<project-id>-tfstate`. GitHub Actions applies `infra/prod` after Andy approves the plan ([ADR-0124](../adr/0124-apply-terraform-from-github-after-andys-approval.md)); the approval holds while newer merges leave the plan the same ([ADR-0280](../adr/0280-an-approved-apply-survives-merges-that-keep-its-plan.md)), and Andy applies `infra/dns` by hand; agents apply neither.

Terraform never picks the running image: `.github/workflows/deploy-prod.yml` builds and ships both images on every merge to `main`, with the settings Terraform keeps in Secret Manager ([ADR-0110](../adr/0110-deploy-from-github-actions-and-terraform-never-picks-the-image.md), [runbook](../../runbooks/deploys.md)).

A deploy that brings server errors goes back on its own, alerts go out by email, the database is backed up daily, and a workflow takes the site offline at $20 a month ([ADR-0111](../adr/0111-alerts-backups-rollback-and-a-spending-stop.md), [runbook](../../runbooks/alerts.md)). `.github/workflows/restore-practice.yml`, started by hand, restores the newest backup into a separate database, counts it and deletes it ([ADR-0373](../adr/0373-practice-a-database-restore-from-github.md)).

A second Cloud Run job, `medi-video-forecast`, runs `apps/api/cmd/videoforecast` hourly in the morning as its own account; its Gemini key is copied from GitHub by each deploy and Terraform makes its YouTube key ([ADR-0153](../adr/0153-video-job-and-how-its-two-keys-get-there.md)). The job `medi-alerts` runs `apps/api/cmd/alerts` every 30 minutes, day and night, as its own account ([ADR-0337](../adr/0337-alert-check-every-30-minutes.md)).

The key that signs phone notifications is made by the first deploy after its secret exists, and never replaced by a later one ([ADR-0283](../adr/0283-the-deploy-makes-the-push-signing-key-once.md), [runbook](../../runbooks/replace-push-key.md)).
