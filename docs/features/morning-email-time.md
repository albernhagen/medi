# When the daily email comes

Each person picks when they get the [daily email](daily-digest.md): a send time, its time zone, and how long it may wait for an avalanche forecast that is not out (MEDI-780, [ADR-0965](../architecture/adr/0965-each-person-has-their-own-email-send-time.md)). Security: [morning-email-time.md](../security/morning-email-time.md).

One in, one out: adds one stored field and two API routes. In return the shared cutoff, `MEDI_DIGEST_SCHEDULE_END`, no longer decides anything about the email.

## Product

The Alerts page has a "Morning email" group:

| On the page                               | Setting     | Values                                                                          | Without a choice |
| ----------------------------------------- | ----------- | ------------------------------------------------------------------------------- | ---------------- |
| Send at                                   | `sendAt`    | 04:00 to 10:00, every 15 minutes                                                | `06:00`          |
| Time zone                                 | `timeZone`  | Any IANA name, such as `America/Denver`; the browser's own is first in the list | `America/Denver` |
| Wait for today's avalanche forecast until | `waitUntil` | "Don't wait" (the send time), or every 15 minutes to 4 hours after it           | Don't wait       |

- **Every change saves at once**, and the next run uses it. A failed save says so and shows what is saved. Another send time keeps "Don't wait", and moves a wait that no longer fits to the nearest one that does.
- **When it goes out.** At the first run at or after the send time, on that clock in that zone, also on the days daylight saving changes. Once for each of the person's own dates.
- **Waiting.** While a forecast is missing and the wait-until time has not come, nothing goes. From then on the email goes with a note ([which forecasts it waits for](daily-digest.md#waiting-for-the-avalanche-forecast)).
- **Catching up.** When no run came at the send time, the next one sends, up to 6 hours late. After that nothing is sent for that day.
- **Two accounts with one email address** share the earliest send time either saved, with its zone and wait. An account that saved nothing doesn't count.
- **Not all day yet.** The schedule runs from 05:30 to 07:30 in Denver. A send time up to 6 hours before 05:30 there goes out at 05:30. With any other send time outside those hours there is no email at all, because no run comes within the 6 hours after it. That includes early morning times in zones far ahead of Denver, such as 06:00 in London. A wait that ends after 07:30 has the same gap when the forecast stays missing. The page says this in one line, until `MEDI_DIGEST_SCHEDULE_ALLDAY=true` is set on the web server. Set it in the change that makes the schedule run all day.
- The phone's morning summary doesn't follow these settings; it comes [as before](avalanche-alerts.md).

| Route                   | Body                                                                             | Success                          |
| ----------------------- | -------------------------------------------------------------------------------- | -------------------------------- |
| `GET /me/morning-email` | none                                                                             | 200 with the three settings      |
| `PUT /me/morning-email` | `{"sendAt": "06:00", "timeZone": "America/Denver", "waitUntil": "07:30"}`, whole | 200 with the settings, now saved |

- `waitUntil` left out of a `PUT` means don't wait.
- **Refused, and nothing is saved** (400): a send time outside 04:00 to 10:00 or off the 15 minutes, an unknown time zone, a wait before the send time or over 4 hours after it (`invalid_morning_email`, with a sentence naming the setting); a body that isn't a JSON object of text, or over 4 KB (`invalid_request`).
- **503 `morning_email_unavailable`**: Firestore failed.
- Stored settings the API can't make sense of read as the defaults, which are what the email goes by, and the API logs it.

## Architecture

- **Domain** (`apps/api/internal/morningemail`): the limits and defaults, `Parse`, and what a run asks: `Due`, `WaitOver`, `Day`, `Noon` and `Earliest`. It owns the `Store` port and imports no other Medi package. `morningemailtest` has the in-memory store.
- **Storage** (`internal/morningemail/firestoremorningemail`): the map `morningEmail` on `users/{uid}`, all text. It names only that field, so the units and the two counters there stay.
- **Routes:** `apps/api/cmd/api/morningemail.go`.
- **Daily email** (`internal/digest`): `Run` looks up the person's accounts, reads their settings through its `SendTimes` port (the same store) and passes over anyone not due before it reads an area or a forecast. Settings it can't read count as the defaults, and the log says `could not read the send time; using the default` with the hashed recipient. The closing line counts who is `not due now`.
- **Steps after the emails** (`cmd/digest/water.go`): a run with nobody due skips them all, so it calls no forecast, Open-Meteo or avalanche source. It still records how it ended. From 07:00 to 08:00 in Denver (`digest.CollectionHour`) every run takes the steps, so the water and avalanche history miss no day, whenever people get their email.
- **Web** (`apps/web/app/notifications`): `morning-email.ts` has the rules and the port, `morning-email-section.tsx` the group, `morning-email-session.ts` its saves. They run one at a time and survive the Back button, as the [alerts'](notifications-page.md#architecture) do. A save still running when other units draw the page again (MEDI-901) goes on too.
- **Tests:** beside each of these files, and `cmd/digest/main_test.go` for a run with the settings in Firestore.

## Try it on the local stack

With [made-up data](mock-data.md) up, sign in and pick a send time on the Alerts page. Then make the schedule cover it, in Denver's time and with the compose files you started the stack with:

```sh
MEDI_DIGEST_SCHEDULE_START=09:00 MEDI_DIGEST_SCHEDULE_END=09:45 MEDI_DIGEST_SCHEDULE_INTERVAL=5m \
  docker compose -f compose.yaml -f compose.mock.yaml up -d digest-cron
docker compose logs -f digest-cron
```

At any other time of day, pick a time zone where it is morning now and a send time under 6 hours ago there, then [run the digest once](mock-data.md#run-the-video-job-and-the-email-once).
