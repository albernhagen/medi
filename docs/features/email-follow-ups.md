# Follow-ups to the daily email

Two alerts tell a person what came after their [daily email](daily-digest.md) (MEDI-783, [ADR-0937](../architecture/adr/0937-the-alert-check-follows-up-on-the-daily-email.md)): today's avalanche forecast, when the email went out without it, and Chris Tomer's new video. They are two more rules in the [alert check](avalanche-alerts.md), which has the quiet hours, caps, grouping, invite check and how to run it. People choose both on the [Alerts page](notifications-page.md), for each area; both start on by email and off by phone. Security: [avalanche-alerts.md](../security/avalanche-alerts.md).

One in, one out: adds no screen, store or route. Each alert adds a row to the Alerts page; nothing goes, because Medi told nobody about either.

## Product

**Avalanche forecast after the morning email** (`forecastAfterEmail`) goes when the forecast for today is published for an area that was in today's email without it. The email then had yesterday's forecast, a note or nothing.

```text
Alta
Today's avalanche forecast is out, published Wed Dec 30, 7:05 AM MST. Above treeline 3 Considerable, Near treeline 3 Considerable, Below treeline 2 Moderate. Up from 2 Moderate in your email.
Bottom line: Wind slabs sit on a weak layer.
From Utah Avalanche Center.
```

- Once for each area and day, whatever the center updates later that day.
- "Up from" or "Down from" compares today's highest danger with what the email gave for today. It is left out when the email had no rating for today, as when yesterday's forecast had expired.
- A center's "summary", which has no danger ratings, is not a forecast and sends nothing.
- "Today's" is the digest's rule: in force at noon America/Denver and published by then. One published after noon that ends before the next noon also counts. So a center's evening forecast, which is for tomorrow, is never sent.
- Nothing goes before the day's email is out, for an area that was not in it, or when it had the forecast.

**Chris Tomer's new video** (`newVideo`) goes once its [summaries](tomer-video-summary.md) are stored: one message for each person and video.

```text
Chris Tomer's new video
Published Wed Dec 30, 8:46 AM MST. Summarized by AI from his video.

Red Mountain Pass, Molas Pass
A big storm lands Friday.
What changed: It's a day later than he said before.
```

- Areas in the same county share a summary, so it shows once, with their names and a link to the first one's page.
- The takeaway and "What changed" are the stored lines, unchanged. A summary with neither says that the rest is on the area's page.
- An area the video says nothing for is left out. With none left, nothing is sent.
- The video job writes one county after the other. While one of the person's counties has no summary, the message waits, at most 30 minutes from the video's first summary. Then it goes without that area. This includes a county whose lookup failed.
- When a check does not look a county up at all (60 lookups, 3 failed ones or 2 minutes of lookups are used up), nothing goes and a later check asks.
- It goes when it is outside quiet hours at every one of the person's areas with it on.

**Safety alerts come first.**

- The check sends everyone's avalanche, snow and weather alerts before it looks up any county for the video.
- A late forecast shares an email with a safety alert for the same person. The video then has its own email. Without a safety alert, the late forecast and the video share one.
- Of the 20 alert emails a day, an email with only follow-ups goes only while fewer than 10 have gone. The rest are kept for safety alerts, which people turn on themselves. A stopped follow-up is tried again while it still holds.

The prod check runs every 30 minutes, so a follow-up arrives within about 35 minutes of the forecast or summary, or up to an hour when it waits for a county.

## Limits

- **A video that the email already had is still told,** once. This happens when he publishes in the evening: the video job picks it up before the next email. It also happens on the day this is released.
- **A video over 48 hours old is not told,** though the area page and the email still show its summary.
- **An area saved after the message went out** gets none for that video.
- **When the record of what the email carried can't be written,** or Resend answers that it had sent the email before, the person gets no late forecast that day ([R-MEDI-783](../security/risks/R-MEDI-783.md)).
- The check finds an area's county with one lookup at OpenStreetMap, only for a video the person was not told about. When the video says nothing for any of their areas, that is recorded, and nothing is looked up again until a summary or an area changes.
- No Open-Meteo or Claude call; a test fails on one.

## Architecture

All in `apps/api`:

- `internal/alerts/alertcheck/followups.go`: both rules, over two ports: `Emailed` (what the email carried) and `Videos` (the newest video, its stored summaries and a point's county). `message.go` has the words.
- `internal/digest`: after each send, `SentLog.Carried` records a `SentArea` for each area. `PublishedFor` says which day a forecast is for, for the email and the check alike. `firestoresent` keeps it in the `digestSent` document ([data.md](../architecture/data.md)).
- `internal/alerts/alertjob/videos.go`: reads the stored transcript and summaries and looks up counties as the video job does.

Tests: `alertcheck/followups_test.go` (both rules, grouping, safety alerts first, sending once with checks at the same time), `alertjob/videos_test.go` (the whole check over what the other jobs store, with no other host called), `digest/carried_test.go` and `firestoresent_test.go`.
