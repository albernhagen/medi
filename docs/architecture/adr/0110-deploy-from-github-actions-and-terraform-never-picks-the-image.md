---
title: Merges to main deploy themselves, and Terraform never picks the running image
status: proposed; its applies by Andy superseded by ADR-0124
date: 2026-12-29
---

# ADR-0110: Merges to main deploy themselves, and Terraform never picks the running image

## Context

[ADR-0085](0085-private-api-behind-the-web-service-and-own-dns-record.md) had Andy build and push images by hand and set `image_tag` in `terraform.tfvars`. Two things went wrong on 2026-12-29. Every release needed Andy, and an apply with a stale or empty `image_tag` changed or removed the running services. Andy asked for automatic deploys and for applies that never overwrite the deployed image.

## Decision

This replaces ADR-0085's "images are built and pushed by hand" and its `image_tag` switch. The rest of ADR-0085 stands.

- **`deploy-prod.yml` deploys every merge to `main` that changes the app.** It builds both images, then ships the API, the digest job and the web app. Each service gets a new revision without traffic, which takes over only if it starts and answers. It uses Andy Intelligence's `cloud-run-safe-deploy` action.
- **Terraform ignores the services' and the job's whole template,** not only the image. Terraform sends the whole template with any update, so a plan made before a deploy and applied after it would put the old image back.
- **Settings still live in Terraform.** It writes each service's settings to a Secret Manager secret, and each deploy ships them with its image. A settings change goes live with the next deploy. The format is the deploy action's, checked by [`runtimeSettings`](https://github.com/albernhagen/andy-intelligence/blob/782efb04573cead95155f26a1d2cfee79e47976e/scripts/cloud-run-deploy.mjs): an unknown field or a bad value stops the deploy before anything ships. The digest job's settings are read by `infra/prod/deploy-digest.sh` instead.
- **No stored key.** GitHub Actions signs in through Workload Identity Federation as `medi-deploy`. Only `deploy-prod.yml` on `main` of this repo can do that. The account can push images, update the two services and the job, and read those settings. It can't change IAM or run Terraform. It has no direct grant on the app's secrets or Firestore, but it deploys code that runs as the accounts that do, so it is as sensitive as they are (R-MEDI-DEPLOY in [prod-infra.md](../../security/prod-infra.md)).
- **Andy still runs every `terraform apply`.**

## Rejected

- **Andy Intelligence's `cloud-run` deploy kind:** it ships one image to one service. Medi has two images, two services and a job. Its deploy action is reused.
- **Ignoring only the image in Terraform:** it leaves the stale-plan case above open.
- **Terraform in CI with the new tag:** the deployer would need rights over IAM, secrets and billing.

## Consequences

- A setting changed in Terraform does nothing until a deploy runs.
- The API ships before the web app, so an API change must keep working with the previous web app for a few minutes.
- If the web app fails its checks, the new API stays live with the old web app until a fix or a rollback.
- Database changes need the same care: nothing here migrates or rolls back data.
