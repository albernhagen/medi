---
title: The digest claims a per-person, per-day sent record in Firestore before each send
status: proposed; the record also holds what the sent email carried for each area since ADR-0972
date: 2026-12-27
---

# ADR-0090: The digest claims a per-person, per-day sent record in Firestore before each send

## Context

The digest command (ADR-0081) will run as a job every 15 minutes, so it can send once the avalanche forecast is out. Two runs can overlap, and a run can be retried. Nothing records what was sent, so every run would email everyone again. MEDI-172 asks for at most one digest per person per day, a retry when a send fails, and a per-run send cap.

## Decision

- **A new port, `digest.SentLog`**, with `Claim(email, day)` and `Release(email, day)`. `Claim` returns true only for the call that created the record. The domain claims after it knows the person has areas and right before the send. It sends only on a won claim, and releases on a failed send. A failed claim (Firestore down) skips the person: no send without a record.
- **The day is the date in America/Denver** (`digest.Day`), the time zone of Medi's users and the avalanche centers they read. The digest package embeds `time/tzdata`, so the zone loads on any system.
- **The adapter, `internal/digest/firestoresent`**, stores the record as the Firestore document `digestSent/{YYYY-MM-DD}_{hex SHA-256 of the email}`, with fields `day` and `claimedAt`. `Claim` is one `createDocument` call with that ID. Firestore creates a document atomically and answers 409 ALREADY_EXISTS when it exists, so of two runs that claim at once exactly one wins. Firestore can also answer 409 ABORTED (contention) while the other create is still going on, so `Claim` then asks again, at most 5 times with a short random wait. If it still can't tell, or on any other status, it returns an error. `Release` is one delete. The ID uses the email's hash, so the email isn't stored; the person is the invited email, because the digest is one email per invited email (ADR-0081), whatever the number of accounts.
- **A per-run send cap.** `digest.Options.SendCap`, set by the command's `-send-cap` flag (default `digest.DefaultSendCap`, 25; 1 to 100). It counts send attempts, failed ones included. Before claiming past the cap the run logs `send cap reached`, sets `Report.CapReached`, and stops; the command exits with code 1 on purpose: Medi has about 10 invited friends, so reaching the cap means something is off and should show as a failed run. Raise the flag if the list grows past it. People past the cap have no record, so the next run reaches them. This sits under the existing 100-recipient check on the invite list.

Rejected:

- **A transaction that reads then writes the record** (as `claudeCalls` does, ADR-0079). It takes three or four calls where one create does. A create with a fixed ID already gives the atomic "only if absent" we need.
- **Recording the send after it succeeds.** Two overlapping runs would both send before either records it.
- **Keying by Firebase user ID.** One invited email can have two accounts and gets one email, so the email is the unit.

## Consequences

- Overlapping runs email each person at most once per Denver date. A run on the next Denver date sends again.
- If the mail server queued a message but the send reported a failure, the release lets the next run send a second copy (R-MEDI-172). We accept that over missing a day.
- A release that fails leaves the record, so that person gets no digest that day; the run logs it.
- A run killed outright between the claim and the end of the send (out of memory, a lost machine) also leaves the record, so that one person gets no digest that day, and nothing logs it (R-MEDI-172-2). The window is one send, a few seconds. On a normal stop (SIGTERM or Ctrl-C) the run finishes that send, or releases the claim if it fails, then stops. We don't let a later run take over an old claim: it can't tell a run that died before the send from one that died just after it, so a takeover would risk a second email. `claimedAt` is there for a person who looks into it.
- Each send costs one more Firestore write, and each skip one refused write. For about 10 people every 15 minutes that is well inside the free tier.
- Records are never deleted. Each is a few bytes; a Firestore TTL policy on `claimedAt` can clear them later.
- At deploy, the job's service account needs create and delete on `digestSent` as well as its reads.
