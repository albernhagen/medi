---
title: The alert check follows up the morning email with a late avalanche forecast and Chris Tomer's new video
status: proposed
date: 2027-01-01
---

# ADR-0972: The alert check follows up the morning email with a late avalanche forecast and Chris Tomer's new video

Amends [ADR-0090](0090-digest-sent-record-claimed-in-firestore.md) (the daily email's sent record holds only the day and the claim's time) and [ADR-0323](0323-avalanche-alerts.md) (every alert but the phone summary is claimed for one area). Ticket MEDI-783.

## Context

The daily email goes between 05:30 and 07:30 Denver time. Many avalanche centers publish at 7 or 8 AM, and Chris Tomer's video comes out between about 7:40 AM and 1 PM, so the email can't carry them (MEDI-783). Andy asked on 2026-12-31 for forecasts "after avy and tomer release", and early too. The `medi-alerts` job already checks for alerts every 30 minutes with the mail and phone keys ([ADR-0337](0337-alert-check-every-30-minutes.md)).

## Decision

- **Two more alert types of the same check,** `forecastAfterEmail` and `newVideo`, per area, on by email and off by phone. No new job, schedule or key. The video job doesn't run the check.
- **The digest records what each email carried.** After a send it adds `areas` to the person's `digestSent` record: for each area ID, whether the email had the day's avalanche forecast and the highest danger it gave. The check sends a forecast follow-up only when that record says the email lacked it. No record means no follow-up: a missed one is better than one that repeats the email.
- **The forecast is claimed once an area and day.** The day is the email's, in Denver, and "today's forecast" is the email's own rule.
- **The video is claimed once a person, route and video, not an area.** A text stored later, such as a county's own after its neighbor's was borrowed ([ADR-0952](0952-always-show-the-newest-stored-video-summary.md)), then can't cause a second message. So that no area is missed, the check waits while an area has no text and the last one it found is under 15 minutes old. An area whose county or text can't be read is not one without text: the message waits for a later check, and goes without that area only once the last text found is 3 hours old.
- **The check looks up each area's county at OpenStreetMap's Nominatim,** because summaries are stored by county. It gets the coordinates of saved points, as it does from the daily email and the video job. It is asked only while there is a video from the last 24 hours that the person has not been told of. The answer (county, state and country) is kept in a new collection, `alertPlaces`, by a hash of the point, so each point is asked for once and the 60 lookups a check allows are never spent on the same points again. An answer without a state or country can be an incomplete one, so it is kept for an hour only and the point is then asked for again.
- **Lookups come after everyone's other alerts,** in a second pass of the check with 90 seconds for them, so a slow Nominatim delays no danger or warning. A person whose counties are all kept gets the video in the same email as their other alerts.
- **Emails that hold only follow-ups stop at 12 a day,** of the 20 alert emails, counted in `alertFollowUpSends`. The other 8 are left for danger, forecasts, warnings and snow.
- **Messages now quote a source.** They carry the center's bottom line, as the daily email does, and his stored takeaway and "What changed" line, as plain text.

## Options not taken

- **Extra digest runs late in the morning, or the check inside the video job.** The first repeats the digest's work. The second needs the mail and phone keys on one more job.
- **A video claim for each area.** An area whose text comes an hour later would be told, but as a second message about one video.
- **Keep the county on the saved area.** A new stored field that the check would have to write into people's areas, beside the API's own writes.
- **Compare publish times instead of recording.** The email's send time and the forecast's publish time don't say whether the email's read got the new forecast.

## Consequences

- Two alerts are on by email for everyone, inside the 20 alert emails a day that danger and warning emails share. About 6 people with both, in separate emails, fill the follow-ups' 12; the rest of that day's follow-ups don't arrive until the count starts again.
- An area whose video text is stored after the message went is not told.
- A person whose areas' counties are not all kept yet can get the video in an email of its own, after their other alerts.
- `alertPlaces` is a second store the alert check writes. Nothing is replaced: no county of a saved point was stored before.
