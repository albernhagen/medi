# Follow-ups to the morning email

Some news comes out after the [daily email](daily-digest.md) has gone. Chris Tomer's video comes out between about 7:40 AM and 1 PM Denver time, and many avalanche centers publish at 7 or 8 AM. Medi sends one short follow-up when each lands (MEDI-783, [ADR-0972](../architecture/adr/0972-follow-ups-from-the-alert-check.md)). They are two more alerts of the [alert check](avalanche-alerts.md), which has the quiet hours, caps, grouping, invite check and how to run it. Security: [avalanche-alerts.md](../security/avalanche-alerts.md).

One in, one out: adds no screen, route or job. It adds two Firestore collections, each point's county (`alertPlaces`) and the day's count of follow-up emails (`alertFollowUpSends`); nothing goes, because neither was stored before. Two rows join the [Alerts page](notifications-page.md), and nothing goes, because nothing told people of either.

## Product

People choose both for each area on the Alerts page. Email is on and phone is off until they change it.

**Avalanche forecast after the morning email** (`forecastAfterEmail`) goes when today's forecast is out for an area whose daily email that day went without it. That email had the forecast of the day before, or a note that today's was not out.

```text
Alta
Today's avalanche forecast is out. Danger today 3 Considerable, up from 2 Moderate in your morning email. Above treeline 3 Considerable, near treeline 3 Considerable, below treeline 2 Moderate.
Wind slabs on north slopes. Choose slopes under 30 degrees.
From Utah Avalanche Center.
```

- Once for each area and day. A correction later that day is not told.
- "Up from" or "down from" shows when the highest danger differs from the one the email gave for today.
- The second paragraph is the center's own bottom line, or its message when it has none, cut at 2,000 characters by email and 300 by phone.
- Nothing goes when the email already had today's forecast, when that day's email has not been sent, or for an area the email left out.
- "Today's forecast" follows the daily email's rule: published by noon in Denver and in force at noon. It must still be in force when the check runs. One that comes out after noon counts as the next day's, so it gets no follow-up.
- A center that publishes only on its own page gets "The center publishes it on its own page." in place of the danger.

**New Chris Tomer video** (`newVideo`) goes when his newest video has a [stored summary](tomer-video-summary.md) for the person's areas.

```text
Chris Tomer's new video
Published Fri Jan 1, 8:45 AM MST. Summarized by AI from his video.

Red Mountain Pass, Ophir
Next storm Jan 2 to 4, and he is fairly sure.
What changed: Slower by 12 hours.
```

- **One message a person for each video,** by each route they chose, however many areas and accounts they have. Areas with the same text share one entry.
- **The text is the one the area's Tomer tab shows for that video:** the county's own, or another county's from the same [mountain region](mountain-regions.md) without the lines that name that county. Two areas in one region can then differ by a line, and each gets its own entry. An older video's text is never used.
- **Areas with no text for the video are left out.** With none, nothing goes. An area whose text is stored after the message went gets no second one; its page shows it.
- **It waits for texts on their way.** The video job writes them one county at a time. While one of the person's areas has none and the last text is under 15 minutes old, the check leaves the message to the next one.
- **It waits for an area it can't read.** When the county lookup or a read fails, nothing goes and the next check tries again. Once the last text found is 3 hours old, the message goes without that area.
- **A video is news for 24 hours.** Someone invited later than that first hears of the next one.
- **Quiet hours:** it waits until no area in the message is in them.
- When only his other lines are stored, it says "No takeaway for here. The rest of what he says is in Medi."

Both arrive within about 35 minutes of being published (forecast) or summarized (video), from the check at 10 and 40 minutes past each hour. The video job runs at 5 past, so its texts are usually told at 10 or 40 past.

## Limits

- Both are on by email for everyone. Of the 20 alert emails a day, at most 12 may hold only follow-ups, so 8 stay for danger, forecast, warning and snow emails. With 6 people who each get both, separately, the 12 are used up. An email that holds one of those other alerts counts toward the 20 only. What a cap stops is tried again by later checks, and logged.
- When the record of what an email carried can't be written, that person gets no forecast follow-up that day. The digest logs `could not record what the email carried`.
- No Claude or Open-Meteo call. A test runs both follow-ups over fakes and fails on a request to any other host.

## Architecture

All in `apps/api`:

- `internal/alerts/alertcheck/followups.go`: both rules. `afterEmail` is a pure function over the forecast and what the email carried. `newVideo` gathers the texts for one message and decides whether to wait. A video that needs a county looked up goes in a second pass (`laterVideos`), after everyone's other alerts. Both use the check's claims, so two checks at once send each once. The video's claim has no area.
- `internal/digest`: after each send the digest calls `SentLog.Record` with, for each area ID, whether the email carried the day's forecast and the danger it gave. It reads both from the email it wrote. `internal/digest/firestoresent` keeps them on the day's sent record ([data.md](../architecture/data.md)).
- `internal/videosummary`: `ForVideo` gives one video's text for a place. The area page picks its text through it too.
- `internal/alerts/alertjob`: `storedVideos` reads the stored transcripts and summaries. `NewPlaces` asks OpenStreetMap's Nominatim for each area's county, at most once a second, 60 times and 90 seconds a check, and no more after 3 failures. It is asked only while there is a video the person has not been told of, and only for a point not asked for before: `firestorealerts.Places` keeps the answers. One without a state or country is kept for an hour, and the area counts as one with no text until then. Points past the cap are asked for at the next check.

Tests: `alertcheck/followups_test.go` (every rule, and checks at once), `alertjob_test.go` (`TestFollowUps_EndToEnd`: a refused county beside a written one and a lookup that fails once, over a fake Firestore and Resend; the two caps; more points than one check looks up; an answer without a country), `firestorealerts/places_test.go`, `internal/digest/carried_test.go`, `firestoresent_test.go` and `videosummary/shown_test.go`.
