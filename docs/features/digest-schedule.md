# Digest schedule (local)

With the local stack up, a `digest-cron` service runs the [digest command](daily-digest.md) on its own: every 15 minutes from 05:30 to 07:30 America/Denver, both ends included (MEDI-171, [ADR-0087](../architecture/adr/0087-local-digest-schedule-with-a-small-go-scheduler-in-compose.md)). Each run sends to a person only once their avalanche forecasts for the day are out; the 07:30 run, the cutoff, sends to everyone left with a note ([daily digest](daily-digest.md#waiting-for-the-avalanche-forecast), MEDI-173).

## Change the times

Set any of these in your shell (or edit the defaults in `compose.yaml`), then `docker compose up -d digest-cron`. No rebuild or code change.

| Variable                        | Default          | Meaning                                                                                             |
| ------------------------------- | ---------------- | --------------------------------------------------------------------------------------------------- |
| `MEDI_DIGEST_SCHEDULE_START`    | `05:30`          | First run each day, `HH:MM`                                                                         |
| `MEDI_DIGEST_SCHEDULE_END`      | `07:30`          | Last run each day, `HH:MM`; not before the start. Also the digest's cutoff, read in America/Denver  |
| `MEDI_DIGEST_SCHEDULE_INTERVAL` | `15m`            | Whole minutes, from `1m` to `24h`                                                                   |
| `MEDI_DIGEST_SCHEDULE_TIMEZONE` | `America/Denver` | IANA zone name; daylight saving follows the zone. The digest itself only runs with `America/Denver` |

A bad value stops the service at start with the reason.

## Check it

```sh
docker compose logs -f digest-cron
```

You see `digest schedule started` with the next run time, then for each run `digest run started` and `digest run ended` with `status=ok` or `status=failed` and the duration, then `digest next run`. For a quick test, set the window a few minutes ahead with a `1m` interval.

A failed run is logged and the next one still happens. A run never overlaps another, and one run stops after 10 minutes. A stopped run gets SIGTERM and up to 15 seconds to finish the email it is sending.

## Code

`apps/api/internal/digestschedule` (next run time, pure) and `apps/api/cmd/digestcron` (the loop). Security: [daily-digest](../security/daily-digest.md).
