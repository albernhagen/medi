---
title: The API is private behind the web service, and Medi manages only its own DNS record
status: proposed
date: 2026-12-27
---

# ADR-0085: The API is private behind the web service, and Medi manages only its own DNS record

## Context

Medi goes online for about 10 invited friends, inside a $10 monthly budget. The browser already talks only to the web server, which calls the API (ADR-0032). The digest is a command (ADR-0081). The zone `andybernhagen.com` is on Cloudflare, where the andy-intelligence repo manages its records in its own Terraform state. Andy wants Medi to manage its own.

## Decision

- **Two Cloud Run services and one job**, in `infra/prod`: `medi-web`, `medi-api` and `medi-digest`. Services scale to zero and stop at one instance. The API needs that limit too: its Open-Meteo cap and rate limit are counted in memory.
- **Only `medi-web` is public.** `medi-api` has a run.app URL, but IAM refuses every caller except the web service's account. The web server sends a Google identity token in `X-Serverless-Authorization`, and the user's Firebase token stays in `Authorization`, so the API still checks who the user is.
- **The digest never calls the API.** It uses the same Go packages in process, so its account has no invoker role. Cloud Scheduler starts it through the Cloud Run API with an account that can do only that. There is no API route that sends email.
- **One account per process**, no keys. Each secret is readable only by the accounts that use it. Terraform makes empty secrets; Andy adds the values with `gcloud`, so none is in Terraform state.
- **Google sign-in is set up by hand** in the Firebase console. Terraform could do it, but the OAuth client secret would then be in its state.
- **Images are built and pushed by hand,** tagged with the commit, and `image_tag` in `terraform.tfvars` picks the one that runs. No CI job holds cloud credentials.
- **Each part turns on with a variable** (`image_tag`, `map_custom_domain`, `google_client_id`, `digest_from`, `digest_schedule_enabled`), so the runbook applies and checks one step at a time.
- **DNS:** Medi has its own root, `infra/dns`, with its own state (prefix `dns` in Medi's bucket) and its own Cloudflare token. It manages exactly one record, the DNS-only CNAME `medi.andybernhagen.com`. andy-intelligence keeps every other record, including the Search Console TXT that proves ownership of the domain. Each record is in one state only.

## Rejected

- **A load balancer in front of Cloud Run:** about $18 a month, over the budget. The Cloud Run domain mapping is free. It is a Preview feature; andy-intelligence has used it since November.
- **API ingress limited to internal traffic:** the web service would need a VPC to reach it. IAM already refuses strangers.
- **Adding Medi's record to andy-intelligence's `infra/dns`:** a Medi change would need a change and an apply in another project.

## Consequences

- A deploy is a few commands by Andy, not automatic. Deploying from CI is a later decision, because it needs a cloud identity for GitHub Actions.
- The digest job needs `/app/digest` in the api image. Its own change adds that, so `digest_from` stays empty until an image with it is running (runbook step 12).
- After a quiet spell the first page takes a few seconds longer, while both services start.
- The Cloudflare token can edit the whole shared zone, because Cloudflare can't limit one to a record (R-MEDI-201).
