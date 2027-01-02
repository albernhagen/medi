---
title: Each account has its own send time, time zone and wait for the daily email, and its day is the reader's
status: proposed
date: 2027-01-01
---

# ADR-0965: Each account has its own send time, time zone and wait for the daily email, and its day is the reader's

Amends [ADR-0090](0090-digest-sent-record-claimed-in-firestore.md) (the sent record's date is the reader's, not Denver's) and [ADR-0088](0088-resend-mailer-with-a-firestore-daily-cap.md) (so is the date in Resend's `Idempotency-Key`).

## Context

One setting, `MEDI_DIGEST_SCHEDULE_END` (07:30 in Denver), decided when everyone's daily email stopped waiting for a missing avalanche forecast, and the schedule's first run (05:30) decided when it could first go out. Andy wants it at a time of their own, such as 6:00 (MEDI-780). "Today" was Denver's date for everyone: in the sent record that stops a second email ([ADR-0090](0090-digest-sent-record-claimed-in-firestore.md)), in Resend's one-a-day key and in the rule for which avalanche forecast is today's.

## Decision

- **The settings are one field, `morningEmail`, on `users/{uid}`**: `sendAt`, `timeZone` and `waitUntil`, beside `units` ([ADR-0385](0385-unit-choice-on-the-users-document.md)). Every read and write names only that field. No field means 06:00 in Denver without waiting. `GET` and `PUT /me/morning-email` read and replace all three.
- **The rules live in `internal/morningemail`**, which imports no other Medi package. `internal/digest` imports it: until now that package imported none of Medi's, and this is the one exception, because it holds only rules (as `alerts` is for `areas`, [ADR-0250](0250-alert-choices-on-the-area.md)).
- **Each run decides who is due.** It sends to a person from their send time to 6 hours after it. The job and its schedule don't change, so a run that failed or never started is made up by the next one.
- **A wait is at most 4 hours**, so it always ends at least 2 hours before the 6 hours do.
- **The email's day is the reader's**, in the sent record, Resend's key and the avalanche rule. The steps after the emails that are nobody's own, such as the measured water, keep Denver's.
- **Accounts that share an email address use the earliest send time any of them saved**, with its zone and wait. An account that saved nothing doesn't count, or a forgotten second account would hold the person at 06:00.
- **Settings that can't be read count as the defaults**, and the run logs it. An email at the wrong hour beats none.
- **A run with nobody due stops after reading the people.** It also skips the steps after the emails, which call Open-Meteo and the avalanche centers.
- **Except from 07:00 to 08:00 in Denver**, when every run takes those steps. The measured water and avalanche history are collected day by day, and if every send time fell outside the schedule they would never be collected. This departs from MEDI-780, which says a run with nobody due asks no source. Someone who already has today's email still counts as due until their 6 hours end, so those steps run more than once a morning, as before.

## Consequences

- By default the email no longer waits for a missing forecast, or for an area that couldn't be read. It goes at 06:00 with a note. Before, it waited until 07:30.
- Each run reads every person's account and settings, one Auth lookup and one Firestore document each, before it knows who already has today's email.
- While the schedule runs only from 05:30 to 07:30 in Denver, a send time up to 6 hours before 05:30 there goes out at 05:30. Any other send time outside those hours is never sent, since no run comes within 6 hours after it. That includes early morning times in zones far ahead of Denver, such as 06:00 in London. The Alerts page says so until `MEDI_DIGEST_SCHEDULE_ALLDAY` is `true`.
- A person who changes to a time zone where it is already tomorrow can get that day's email soon after today's.
- `MEDI_DIGEST_SCHEDULE_END` still decides when the phone's morning summary stops waiting ([ADR-0323](0323-avalanche-alerts.md)).

## Options not taken

- **A cron job per person.** One more cloud resource to create and remove for each person, and the 15-minute runs already cover every time on offer.
- **A setting per area.** The email covers all of a person's areas at once.
- **Count the 6 hours from the end of the wait.** An email could then arrive 10 hours after the send time.
