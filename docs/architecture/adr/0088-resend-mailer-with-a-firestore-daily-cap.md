---
title: Digests go through Resend over REST, capped at 50 emails a UTC day in Firestore
status: proposed
date: 2026-12-27
---

# ADR-0088: Digests go through Resend over REST, capped at 50 emails a UTC day in Firestore

## Context

Email must stay on a free tier (brief). Medi shares andy-intelligence's Resend account: 100 emails a day and 3,000 a month, and andy-intelligence stops at about 20 a day. ADR-0081 left a real mailer as a second adapter behind `digest.Mailer`.

## Decision

- **`internal/digest/resendmail`** is a `digest.Mailer`. It posts JSON to `https://api.resend.com/emails` with `net/http`: no SDK, a 10-second timeout, a 64 KB cap on the answer read, and no redirects, so the API key can't follow one to another host. It sends `html` and `text` parts when the message has both. `digest.Message` gains an `HTML` field; `smtpmail` still sends only `Body`.
- **Idempotency.** Each request has `Idempotency-Key: medi-digest-<hash>`, a SHA-256 of the lower-cased recipient and the digest's date in America/Denver (`digest.Day`, ADR-0090), so an evening run never blocks the next morning's email. One digest per person per day is the contract, so the content is left out of the key on purpose: a run repeated after an area changed must not send a second email. Resend repeats its first answer for the same content and answers 409 for other content; `Send` returns that as `digest.ErrAlreadySent`, not as a failed request. The key holds no address. The job's own record of who got today's email (MEDI-172, ADR-0090) stops repeats before they reach the mailer; the key is the second guard. A run that gets `ErrAlreadySent` keeps its record and counts the person as already sent. Resend also answers 409 while the first request with a key is still running, which means the same thing here: another send for this person is under way.
- **Daily cap of 50 per UTC day**, half of Resend's daily limit and 30 above andy-intelligence's use. `digest.SendCounter` is the port; `internal/digest/firestoresends` implements it as `digestSends/{YYYY-MM-DD}` with an integer `count`, taken in one Firestore transaction, as `firestorecalls` does (ADR-0079). The count is taken before the request. It stays used if the request then fails, so the cap can only under-send. If the count can't be read or written, nothing is sent (fail closed).
- **Errors carry the HTTP status and a reason in Medi's own words.** Resend's answer text can quote the address, so it is dropped. An error adds Resend's error name when it is one of the documented ones, and a fixed sentence when the message holds a phrase the code knows, such as an unverified sender domain. (Until 2026-12-29 it was the status only; on the first deploy a bare 403 didn't say that the sender's domain was wrong.) The key and address never appear in an error or log; the refusal log has the cap and the day.
- **Settings** (read by `cmd/digest`, MEDI-204): `MEDI_RESEND_APIKEY` (secret) and `MEDI_DIGEST_FROM`. Mailpit stays the only mailer locally.

## Consequences

- At 10 invited friends the cap is never reached in a normal run. The 3,000-a-month limit is not enforced here: at 50 a day it can't be passed by Medi alone.
- Resend's idempotency keys last 24 hours, enough for same-day retries.
- Secret, Terraform and the live SPF/DKIM check are done by hand, outside this change.
