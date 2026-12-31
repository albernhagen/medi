---
title: The deploy makes the key that signs phone notifications, once
status: proposed
date: 2026-12-31
---

# ADR-0283: The deploy makes the key that signs phone notifications, once

## Context

Medi signs each phone notification with a private key, which Andy wants in Secret Manager ([ADR-0251](0251-web-push-notifications.md)). Somebody has to make that key, and Andy wants no command to run by hand. A phone signs up with the matching public key, so a second key would silently end every sign-up. Cloud Run refuses a setting whose secret has no version.

## Decision

- **Terraform makes the empty secret `medi-push-private-key`.** Only the accounts of the API and the digest job get the right to read it.
- **`deploy-prod.yml` makes the key,** with `infra/prod/deploy-push-key.sh`, before it updates the API and the digest job. The key goes from `openssl` through the script's memory to `gcloud`: not to a file, a log, a command line or the Terraform state.
- **Only when Secret Manager answers that the secret has no version at all.** A disabled or destroyed version counts as one.
- **When it can't tell, it adds none, warns and lets the deploy go on.** Before the first apply Google refuses the question, and that looks the same as any other refusal. If the services already ask for a key that isn't there, Cloud Run refuses the new release and the old one keeps running. It asks for 2 minutes first, because rights from a fresh apply take a while to work.
- **`medi-deploy`, the account deploys run as, may add a version and see which exist.** It may not read one.

## Rejected

- **`tls_private_key` in Terraform:** the key would be in the state.
- **By hand from a laptop or Cloud Shell:** a step for Andy. It stays the way to replace the key on purpose ([runbook](../../runbooks/replace-push-key.md)).
- **The API makes it on first start:** the API would need the right to change its own secret.
- **Fail the deploy when it can't tell:** every deploy between the merge and the first apply would fail.

## Consequences

- One more secret version costs about $0.06 a month.
- `medi-deploy` could still reach the key by deploying an image that prints it, as with every app secret (R-MEDI-DEPLOY in [prod-infra.md](../../security/prod-infra.md)).
- The digest job gets the key before it sends any notification, for the morning alert check (MEDI-587).
