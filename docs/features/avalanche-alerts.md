# Avalanche alerts

Medi tells a person, by email or phone, about high avalanche danger, an avalanche warning or a new avalanche forecast at the areas they chose, and sends the morning summary to their phone (MEDI-587, [ADR-0323](../architecture/adr/0323-avalanche-alerts.md)). People choose on the [Alerts page](notifications-page.md). Security: [avalanche-alerts.md](../security/avalanche-alerts.md).

One in, one out: adds a command and two Firestore collections. Nothing goes, because Medi sent no alerts. It takes the Alerts page's line saying that phone alerts are coming.

## Product

| Alert                                                                | When it goes                                                                                                    |
| -------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| Avalanche danger (`danger`)                                          | The highest danger at any elevation, today or tomorrow, is at or above the level the person chose               |
| Avalanche warning (`avalancheWarning`)                               | The center has an avalanche warning in effect. A watch or a bulletin is not one                                 |
| New avalanche forecast (`newForecast`)                               | The center published a forecast that has not been told yet                                                      |
| Morning summary on the phone (`daily`, [its email](daily-digest.md)) | Once a morning, when the forecast of every chosen area is out, or at the digest's cutoff (07:30 America/Denver) |

- **Once.** A repeat of the same danger level on the same day is not told again. A rise is, from 3 to 4 for example. A fall is not. The next day counts anew. A warning is told once however many days it holds.
- **A US warning whose text can't be read** is told when no warning was told for the area that day or the day before. Otherwise Medi can't tell the old warning from a new one, so it waits until the text can be read.
- **In the evening**, once a center has published tomorrow's forecast, today's danger is the one from the forecast it replaced, as on the [Areas page](area-glance.md) (MEDI-885): "Avalanche danger today 4 High (from the forecast that ended at 4:30 PM), tomorrow 2 Moderate." With none saved, the alert names tomorrow's only.
- **No danger alert** when the forecast has expired, has no rating, says "early season" or can't be read. Nor for a zone whose center publishes only on its own page, such as Utah's: its one rating names no day.
- **Quiet hours:** from 21:00 to 06:00 in the area's own time zone nothing goes. What still holds at 06:00 goes then.
- **Grouped:** everything new at a person's areas in one check is one email, and one notification for each area. Chris Tomer's new video has its own notification. It shares the email only when that has no safety alert (avalanche, snow or weather). Otherwise it goes in a second email ([why](email-follow-ups.md#product)).
- **Four more alerts** go out with the same check: [snow and weather warnings](snow-and-weather-alerts.md), and [a late avalanche forecast and Chris Tomer's new video](email-follow-ups.md), which follow up on the daily email.
- **The check runs every 30 minutes, day and night**, at 10 and 40 minutes past the hour (MEDI-590, [ADR-0337](../architecture/adr/0337-alert-check-every-30-minutes.md)). So an avalanche warning or a forecast published in the afternoon arrives within about 45 minutes, outside quiet hours.

A notification has the area's name as its title and opens the area's page:

```text
Red Mountain Pass
Avalanche danger today 4 High, tomorrow 3 Considerable. From Colorado Avalanche Information Center.
```

The email has the same sentences for each area with a link to its page, and a link to choose what Medi sends. Its subject is `Medi alert: Red Mountain Pass`, or `Medi alerts: 3 areas`.

The morning summary names today's highest danger and the likely snow of the next 24 hours (the range the email's table shows, at the area's default elevation). Under half an inch is left out, and so is snow Medi has no saved forecast for:

```text
Morning summary: danger and 24-hour snow
Red Mountain Pass 3 Considerable, 2 to 9 in. Berthoud Pass 2 Moderate. Alta: no danger rating today.
```

At the cutoff, an area whose forecast is missing says `avalanche forecast not out yet` or `avalanche forecast could not be read`. Before the cutoff the summary waits until it is 06:00 in every chosen area's time zone. From the cutoff on it goes for the areas where it is, and says of the others `left out, still quiet hours there`. It never goes after noon America/Denver. When not every area fits in a notification, it ends with how many are left.

## Limits

- At most 20 alert emails a UTC day, inside the 50 that all of Medi's emails share. An email with only [follow-ups](email-follow-ups.md) goes only while fewer than 10 have gone. At most 200 notifications a person a day ([phone notifications](phone-notifications.md)). An alert that a limit stops is logged and tried again by later checks while it still holds.
- Every send asks the invite list first. Someone taken off it gets nothing.
- Each point's avalanche forecast is read once a check, however many people saved it, through the avalanche service's own cache (one entry for each US zone).
- No Open-Meteo or Claude call. A test runs the whole check over fakes of its sources and fails on a request to any host but Firestore, Resend and the push servers.
- A check stops after 4 minutes, or 1 minute inside the digest. In prod Cloud Run stops the job at 4 minutes 45 seconds.

## Run it

With the local stack up, from `apps/api`:

```sh
MEDI_APP_USERAGENT=https://example.org/contact FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 \
  FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099 go run ./cmd/alerts -project demo-medi
```

It reads the live avalanche forecasts and weather warnings and sends email to Mailpit (http://localhost:8025). For notifications also set `MEDI_PUSH_PRIVATEKEY` and an https `MEDI_PUBLIC_URL`, the same as the API's ([how](phone-notifications.md#try-it-locally)). It prints, for example, `Alerts in project demo-medi: 1 emails, 2 notifications, 0 stopped by a daily cap, 0 failed.` To send again, delete the `alertSent` collection in the emulator UI.

Any other project is the real one: `/app/alerts -project <id>` in the API image, with the digest's settings ([daily-digest.md](daily-digest.md#in-prod)) and `MEDI_PUSH_PRIVATEKEY`. In prod the Cloud Run job `medi-alerts` runs it (`infra/prod/alertcheck.tf`); [what to do when it fails](../runbooks/alerts.md#avalanche-alerts). Never run it by hand on your machine. Exit codes: 0 when nothing failed, 1 when a read or send failed or it stopped early, 2 for a bad setting, which it names without its value.

## Architecture

All in `apps/api`:

- `internal/alerts/alertcheck`: the rules (`rules.go`: `Due`, `Quiet`), the wording (`message.go`) and one check (`alertcheck.go`) over its own ports: saved areas, avalanche forecasts, weather warnings, time zones, claims, email, phone and saved snow.
- `internal/alerts/firestorealerts`: the claims, `alertSent` in [data.md](../architecture/data.md).
- `internal/alerts/alertjob`: wires both to Firestore, Resend, the push servers and the saved Open-Meteo answers. `cmd/alerts` and `cmd/digest/alerts.go` use it.
- `push.Service.Notify` sends to every device of a person. It worked when one push server took it, so a failing second device never makes the first one ring twice.
- In prod only the `medi-alerts` job runs the check: the digest's settings hold `MEDI_DIGEST_ALERTS=off`. Until the Terraform apply that makes the job, the digest's settings lack that line and it goes on checking each morning. The two can also overlap: each alert is claimed first, so it is sent once.
- The owner gets an email after 3 failed runs of the job in a row, or when no run has succeeded for 2 hours ([what to do](../runbooks/alerts.md#avalanche-alerts)).
- In the digest, as on the local stack, the check runs right after the emails and shares the run's avalanche forecasts. It logs `alerts: checked` with its counts. When it fails or breaks off, that is logged and the digest's report and exit code stay the same. A push key it can't read turns off only the notifications.

Tests: `alertcheck/rules_test.go` and `alertcheck_test.go` (every rule and sending once, in memory), `alertjob_test.go` (the whole check over a fake Firestore, Resend and push server), `cmd/alerts/main_test.go` and `cmd/digest/alerts_test.go`.
