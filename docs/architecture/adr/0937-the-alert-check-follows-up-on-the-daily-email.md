---
title: The alert check follows up on the daily email, from a record of what each email carried
status: proposed
date: 2027-01-01
---

# ADR-0937: The alert check follows up on the daily email, from a record of what each email carried

## Context

Chris Tomer's video comes out between about 7:40 AM and 1 PM Denver, and many avalanche centers publish at 7 to 8 AM. The daily email goes between 05:30 and 07:30, so it can't carry them (MEDI-783). The alert check already runs all day, every 30 minutes, and holds the mail and phone keys ([ADR-0337](0337-alert-check-every-30-minutes.md)). It didn't know what an email had said.

## Decision

- **The alert check sends the follow-ups,** as two more alert types, `newVideo` and `forecastAfterEmail`, both on by email and off by phone. The video job does not run the check, so it gets no mail or phone key. This is Andy's answer on the ticket.
- **The digest records what each email carried,** in the `digestSent` document it already claims for the person and day: each area's ID, whether the email had that day's avalanche forecast, and the day's highest danger in it. It writes this after the send. So the check never follows up on an email that is not out, and without the record it sends nothing.
- **One rule says which day a forecast is for,** `digest.PublishedFor`, for the record and the check.
- **Safety alerts come first.** The check finishes everyone's areas, and sends any email with a safety alert, before anything about the video. County lookups then get 2 minutes for everyone. A county not looked up (that time, 60 lookups or 3 failures) holds the message for a later check.
- **Follow-ups leave half of the alert emails for safety alerts.** An email with only follow-ups goes only while fewer than 10 of the day's 20 alert emails have gone. The follow-ups are on by default, and the safety alerts are not.
- **A video is claimed by person, not by area:** one claim by email, and one for each account by phone. The claim has no area.
- **The check finds an area's county at OpenStreetMap,** as the video job does, since summaries are stored by county and areas don't keep theirs. When a video says nothing for a person's areas, the check makes a claim that says so, named by those areas and the video's summaries. Otherwise it would look the same points up every 30 minutes for two days.

## Consequences

- No new store, schedule, key or cost, and no change under `infra/`.
- One more outside service for the check, with at most 60 lookups a run, one a second. It gets the points of saved areas, without who saved them, as it does from the video job.
- A safety alert and the new video that become news in the same check are two emails, not one.
- A follow-up-only email can be stopped by its ceiling while alert emails are left over. It is tried again while it still holds, and is lost if it no longer does when the UTC day ends.
- Each check reads the newest video and its summaries, and one record for each person who wants the forecast follow-up.
- `digestSent` now holds IDs of saved areas. They are random and name nobody.
- A run killed between the send and the record means no forecast follow-up that day.

## Options not taken

- **Running the check from the video job.** Quicker by up to 30 minutes, but that job would need the mail and phone keys.
- **Recording what the email carried before the send.** A check could then follow up on an email that failed to go.
- **Keeping the county on the saved area.** No lookup in the check, but a stored field to fill in for every existing area, for one alert.
- **Following up again when a late county's summary arrives.** Two messages for one video; the ticket asks for one.
