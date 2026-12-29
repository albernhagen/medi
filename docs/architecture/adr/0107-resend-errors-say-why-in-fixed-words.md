---
title: A refused email's error says why, in Medi's own fixed words
status: proposed
date: 2026-12-29
---

# ADR-0107: A refused email's error says why, in Medi's own fixed words

Supersedes one rule of [ADR-0088](0088-resend-mailer-with-a-firestore-daily-cap.md): that errors carry the HTTP status only.

## Context

On the first deploy, the sender's domain was not the one verified in Resend. The log said only `Resend answered 403`, which has several causes, so the wrong domain was hard to find. ADR-0088 dropped Resend's answer because its text can quote the recipient's address.

## Decision

- The error from `internal/digest/resendmail` keeps the HTTP status. It adds Resend's error name when that name is on a fixed list, taken from [Resend's error reference](https://resend.com/docs/api-reference/errors).
- Many refusals share the name `validation_error`. When the message holds a known phrase, the error also adds a fixed sentence, such as "the sender's domain is not verified in Resend; check MEDI_DIGEST_FROM".
- Nothing from the answer is copied into the error: every word comes from the code. An unknown name or message gives the status alone.

## Consequences

- The key and the address still never appear in an error or a log.
- The phrases follow Resend's wording. If Resend changes it, the sentence is missing and the name and status remain.
