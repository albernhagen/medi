# Daily email

The `digest` command: who gets an email, what is in it and when it goes out.

## Where it runs

The daily email is `apps/api/cmd/digest`. With a `demo-` project it runs against the local stack; with the real project it runs as a Cloud Run job from the API image (`/app/digest -project <id>`, the job and schedule set up by hand outside the app code), reads Google's Firestore and Firebase Auth with the job's service account token from the metadata server, and sends through Resend. The project alone picks the mode and the command refuses any mix ([ADR-0103](../adr/0103-digest-runs-against-the-real-project-as-a-cloud-run-job.md)).

In compose, a `digest-cron` service (same image, entrypoint `cmd/digestcron`, which uses `internal/digestschedule`) runs the command every 15 minutes from 05:30 to 07:30 America/Denver; the three values are environment settings ([ADR-0087](../adr/0087-local-digest-schedule-with-a-small-go-scheduler-in-compose.md), [feature](../../features/digest-schedule.md)).

## Recipients and sending

The `internal/digest` domain package walks the invite list and, for each email, finds the Firebase Auth accounts with that email (`internal/digest/authaccounts`, `accounts:lookup` on the emulator or Google's Identity Toolkit), passes over anyone whose send time has not come or was over 6 hours ago (`internal/morningemail`, read through its `SendTimes` port, [ADR-0965](../adr/0965-each-person-has-their-own-email-send-time.md)), reads their saved areas through `internal/areas/firestoreareas`, and sends one email through its `Mailer` port: `internal/digest/smtpmail` delivers to Mailpit, and `internal/digest/resendmail` sends through Resend's REST API at most 50 times a UTC day, counted in the Firestore documents `digestSends/{YYYY-MM-DD}` that `firestore.rules` deny to every client ([ADR-0088](../adr/0088-resend-mailer-with-a-firestore-daily-cap.md)). With Resend a run stops after 3 failed sends in a row.

The digest's Open-Meteo budget is a daily total for all its runs, kept in `digestOpenMeteoCalls/{YYYY-MM-DD}` by `internal/digest/firestoreopenmeteo` behind the budget's `SharedTotal` port; the API's budget stays in memory. A failure for one person is logged and the rest still get theirs; at most 100 recipients a run ([ADR-0081](../adr/0081-plain-digest-command-over-smtp-to-mailpit.md), [feature](../../features/daily-digest.md)).

Before each send it claims a sent record through its `SentLog` port: `internal/digest/firestoresent` creates the Firestore document `digestSent/{date}_{email hash}`, dated in the person's time zone, and Firestore refuses a second create. So overlapping runs send each person at most one digest a day. A failed send deletes the record so a later run retries, and a per-run send cap (default 25) stops the run and logs it ([ADR-0090](../adr/0090-digest-sent-record-claimed-in-firestore.md)).

Before claiming, it asks its `AvalancheSource` port, adapted in `cmd/digest` to the same `internal/avalanche` service, whether each area's forecast for the day is out, and holds the person until it is or until the wait-until time they picked, by default the send time itself, when it sends with a note (MEDI-173). It does not wait for a center whose newest forecast is older than the day before, or that has none (MEDI-774).

## What the email says

The email opens with an overview table, one row per area by name from A to Z, then a short block per area that is not quiet (danger, the start of the bottom line, problems, the AI summary, key weather, alert titles and links into Medi), one line naming the quiet areas, and a link to the Areas page, as an HTML part and a plain-text part (MEDI-305). The email carries no full forecast text: each block links to the area's avalanche and discussion sections on its Medi page (MEDI-472, [ADR-0191](../adr/0191-digest-links-to-medi-for-full-text.md)).

The table's snow (the models' average and likely range, and the 14-day average), today's wind and gusts, rain or thaw note and good-snow label come from the today service in `internal/weather`, which `cmd/digest` builds over the same forecast cache as its weather service, as the API does, so they cost no call of their own. Its danger for today and tomorrow comes from `avalanche.Glance`, over the same avalanche service. Both are the code behind `GET /areas/{id}/glance`, so the email and the API give the same values (MEDI-638, MEDI-767). The table stacks each area as a block on a phone and has columns on a wide screen ([layout](../../features/daily-digest.md#layout)). They come through the digest's `Conditions` port, which `cmd/digest` adapts from `summary.Builder`, over the same weather, avalanche and location services as the API ([ADR-0094](../adr/0094-digest-html-with-forecasts-and-stored-summaries.md)).

Each email is in its reader's units, inches or metric. The run asks its `Units` port right before the summaries; `cmd/digest` answers it from the choice stored on the account (`internal/units/firestoreunits`) with the same rule as `GET /me` (`units.Decide`). A failed read gives inches (MEDI-900, [feature](../../features/daily-digest.md#inches-or-metric)).

The AI summary is a call of its own on that port, `Summary`. The run makes it last, once it has claimed the person's email and read every forecast, so a waiting person costs no Claude request. `cmd/digest/summaries.go` answers it from the shared `summary.Service`, once a run for each share key: a usable stored summary from `summaries/{shareKey}`, or a new one. New ones are limited to 20 Claude requests a day and 4 minutes a run. When there is no new one, `summary.Latest` gives the stored one if it is still current and under 24 hours old ([ADR-0313](../adr/0313-digest-makes-missing-summaries.md)).
