---
title: The owner manages the invite list on the site, and each new person gets a welcome email
status: accepted; its use of GET /me only to show the link amended by ADR-0220
date: 2026-12-30
---

# ADR-0149: The owner manages the invite list on the site, and each new person gets a welcome email

## Context

ADR-0066 left changes to the invite list to a command, `apps/api/cmd/invite`, run with a person's own gcloud login. Andy never wants to run a command on a laptop, and wants people to hear from Medi when they are invited (MEDI-362). This is the first route that changes who may sign in, so it moves a trust boundary.

## Decision

- **One owner, named by its own setting.** `MEDI_OWNEREMAIL` holds one email. The account whose verified token email equals it is the owner; unset, nobody is. It is not `MEDI_CAIC_OWNEREMAIL`, which names up to 3 readers (ADR-0144) and can be emptied without locking the owner out of the invite list.
- **Terraform sets it as a plain setting, not a secret.** `owner_email`, or `alert_email` when that is empty. A new secret needs a value added by hand before the next deploy can start the API. The address is already in the state, and `publicEnv` leaves it out of what a deploy prints.
- **The API decides.** `GET /invites`, `POST /invites`, `POST /invites/welcome` and `POST /invites/remove` sit behind the sign-in check and then an owner check that answers 403 `not_owner`. `GET /me` says whether the caller is the owner; the web app uses that only to show the link.
- **An email never goes in an address**, where logs would keep it. Removing someone is a POST with a body, not a DELETE with the email in the path.
- **The welcome email goes through the digest's Resend adapter**, key, sender and daily cap of 50 (ADR-0088). It has its own idempotency key, one per person and minute. With the digest's key, a welcome would use up that person's digest for the day.
- **At most 20 welcome emails a UTC day**, counted in `welcomeSends/{YYYY-MM-DD}` before the shared count. At least 30 of the 50 are always left for the digest.
- **An invite stands when its email fails.** The answer says what happened to the email. `POST /invites/welcome` sends it again, and only to someone still on the list, so a page left open can't put a removed person back. The API works with no mail settings, and then sends none.
- **At most 100 people**, the number past which the digest refuses to run.

## Consequences

- Inviting someone in prod takes one form. The command stays for local development and for a lost owner setting.
- The API's service account can now read the Resend key, so a flaw in the API could send email as Medi, within the daily cap.
- Welcome emails can take up to 20 of the 50 sends a day.
- Whoever takes over the owner's Google account can invite and remove people.
- Removing someone keeps their saved areas.
