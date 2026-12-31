---
title: CAIC's Regional Discussion is shown to a few named accounts
status: accepted; its digest part superseded by ADR-0191; amended by ADR-0239, which adds a switch on the Admin page
date: 2026-12-30
---

# ADR-0144: CAIC's Regional Discussion is shown to a few named accounts

Supersedes the one-account limit in [ADR-0068](0068-caic-regional-discussion-for-one-account.md) and the owner-only limit in [ADR-0102](0102-caic-discussion-in-the-owners-daily-digest.md). The rest of both stays.

## Context

Andy asked on 2026-12-30 for a second person to have full access to the avalanche reports. The only avalanche text an invited account doesn't get is CAIC's Regional Discussion, which ADR-0068 limits to one account. CAIC's terms prohibit automated reading with no exception for personal use, and Andy accepted that risk while the text went to Andy only. On 2026-12-30 Andy was asked again and accepted it for one second person.

## Decision

- `MEDI_CAIC_OWNEREMAIL` may hold up to 3 emails separated by commas. It keeps its name, so its secret and Terraform don't change. With one email it works as before.
- The page and the digest show the full text to each named account. Every other invited account still gets the link, and the check stays on the server.
- The API and the digest refuse to start with more than 3 emails, or with an entry that isn't one address. The error never holds the value.
- Being named gives no other right. The invites page (MEDI-362) has its own owner setting, so a named account can't manage invites.
- This change shows the text to nobody new. That happens only when Andy adds an email to the secret, which is also how Andy extends the accepted risk to that account.

## Options not taken

- Show it to every invited account: a wider use than Andy asked for, against CAIC's terms.
- A flag on each invite in Firestore: nicer to manage, but it changes the invite list's data and its admin page for one more reader.

## Consequences

- Requests to CAIC don't grow with the accounts: its answers cover all of Colorado and are cached, so the API still asks at most about four times an hour, and a digest run at most three times.
- Medi now passes CAIC's text on to someone other than the person who runs it, which CAIC may object to more than personal reading.
- To stop, remove the email from the secret and deploy.
