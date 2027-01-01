---
title: Alerts are claimed one by one in Firestore, by a check that the digest and a command of its own both run
status: proposed; which command runs the check in prod changed by ADR-0337 (a job of its own every 30 minutes, not the digest); a new video is claimed once a person, with no area (ADR-0972)
date: 2026-12-31
---

# ADR-0323: Alerts are claimed one by one in Firestore, by a check that the digest and a command of its own both run

## Context

People choose alerts for each saved area ([ADR-0250](0250-alert-choices-on-the-area.md)) and can sign a phone up ([ADR-0251](0251-web-push-notifications.md)), but nothing sent any (MEDI-587). Something must decide when to tell someone, tell it once, and share the 50 emails a day that Medi may send. Checks can overlap: the morning digest runs now, and a job that checks all day comes next.

## Decision

- **One check, two callers.** `internal/alerts/alertcheck` holds the rules and one run over the invite list. The new command `cmd/alerts` runs it once. The digest command (the daily email job) runs the same check right after its emails, for at most a minute, so alerts work each morning with no change to the cloud setup. Its failures, a crash in it included, are logged and never change the digest's exit code.
- **One Firestore document for each thing told**, `alertSent/{SHA-256 of person, account, area, alert, route, event}`, created before the send and deleted when the send fails. The create is atomic, as for the daily email ([ADR-0090](0090-digest-sent-record-claimed-in-firestore.md)), so of two checks at once one sends. Both now use one function, `CreateOnce` in `internal/firestorerest`.
- **What counts as one event:**
  - Danger: the area's date and the level, the highest of today and tomorrow. A rise the same day is a new event. A fall is none: before a claim the check looks for a higher level's record that day.
  - Avalanche warning: avalanche.org's ID for it, or a hash of its text for Avalanche Canada, which gives none. A warning whose text can't be read is named by the day. A warning with an ID or text also gets that day's record, on each day it holds, and an unread one is not told when that day or the day before has one. So a failed read never repeats a warning.
  - New forecast: its publish time.
  - Morning summary: the digest's day, once for an account. From the digest's cutoff it no longer waits for an area still in quiet hours and says that it left that area out.
- **Quiet hours come before the claim**, so what still holds at 06:00 goes out then with nothing kept for later.
- **Alert emails have a cap of 20 a UTC day** (`alertSends`), counted before the shared 50. Resend's idempotency key is made from the email's content, so a send repeated after a lost answer arrives once.
- **No Open-Meteo or Claude.** The snow in the phone's morning summary is worked out from an answer already saved in Firestore ([ADR-0115](0115-open-meteo-answers-and-daily-count-in-firestore.md)). The packages hold no client that could fetch one.

## Consequences

- Until the all-day job exists, alerts go out only from 06:00 to 07:30 Colorado time, and in places where it is not yet 06:00 by then (Alaska, and the Pacific zone before 07:00) later or not at all that day.
- An alert is lost when the process is killed between the claim and the send. The daily email has the same gap.
- A person who turns an alert on is told at the next check what already holds then, once.
- Someone whose warning could not be read at first can hear of it a second time once its text can be read. That is better than missing it.
- A new warning that can't be read, within a day of an earlier one, is told only once its text can be read.
- Until the all-day job exists, the phone summary never has an Alaskan or Hawaiian area's danger, and someone with only such areas gets no summary: the last check runs at 07:30 Colorado time.
- Zones whose center publishes only on its own page, as in Utah, get no danger alert: avalanche.org gives one rating there and does not say for which day.
- Records stay in `alertSent`, a few bytes each. About 10 people with a few areas each make some thousands a season.

## Options not taken

- **One "last sent" document an area.** One read instead of several claims, but two checks at once need a transaction on it, and a failed phone send would have to undo part of what an email send wrote.
- **The digest calls the check as a separate process.** A crash could not reach the digest, but the two would not share the avalanche forecasts already read.
- **A summary's snow from the digest's memory.** The email often goes at 05:30 and the phone summary at 06:00, in another run that fetched nothing.
