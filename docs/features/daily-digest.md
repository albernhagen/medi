# Daily digest

A Go command sends each invited user with at least one saved area one email. It opens with a table of all the user's areas, then a short block per area that is not quiet, laid out for a phone (MEDI-305). Full forecast text is not in the email: each block links to it in Medi (MEDI-472, [ADR-0191](../architecture/adr/0191-digest-links-to-medi-for-full-text.md)). Against a `demo-` project it runs on the local stack and delivers to Mailpit, the local test inbox; against the real project it runs as a Cloud Run job and sends through Resend (MEDI-204, [ADR-0103](../architecture/adr/0103-digest-runs-against-the-real-project-as-a-cloud-run-job.md); MEDI-170, [ADR-0081](../architecture/adr/0081-plain-digest-command-over-smtp-to-mailpit.md); MEDI-174, [ADR-0094](../architecture/adr/0094-digest-html-with-forecasts-and-stored-summaries.md)).

## Who gets an email

- Exactly one email per invited email address that has at least one saved area with its daily email on. Two sign-in accounts with the same email share one email.
- An invited user with no saved areas, or who never signed in, gets nothing.
- **Areas left out** (MEDI-586): each area has a "Morning summary" email switch, `daily` in the [alert choices](alert-choices.md). It is on until the person turns it off. An area with it off is nowhere in the email: not the table, a block, the quiet line or a note. The run asks for no forecast for it and doesn't wait for its avalanche forecast. When some are off, the opening line reads `This email covers 2 of your saved areas.` instead of `You have 2 saved areas in Medi.`
- A person with every area off gets no email. The closing line counts them apart, not as failed.
- When two accounts share an email address, an area saved in both is in the email if either has it on.
- If any of a person's stored `daily` email choices can't be read, their email has every area, whatever the other switches say, and the run logs `could not read the daily email choices`. The choices are part of the saved areas' own documents, so when Firestore doesn't answer, the areas read itself fails (see below).
- The water and avalanche history steps after the emails still cover every saved area, whatever the switch says.
- **Right after the emails** the run checks for [avalanche alerts](avalanche-alerts.md) and sends the phone's morning summary (MEDI-587), for at most a minute. A failure there is logged and changes neither the emails nor the exit code. Prod leaves this out (`MEDI_DIGEST_ALERTS=off`), because the `medi-alerts` job runs the check every 30 minutes (MEDI-590).
- **The switch also affects the [forecast records](forecast-records.md)**, the daily copy of what each weather model forecast. They are made only from forecasts Medi already fetched. An area with its email off gets no record on a day nobody opens it in Medi, unless another area at the same rounded point is fetched. That day can't be filled in later, so it is a gap when forecasts are scored. [ADR-0167](../architecture/adr/0167-daily-forecast-records.md) accepts this.
- A user who still has saved areas but whose email was removed from the invite list gets nothing.
- If the account lookup, the areas read or the send fails for one person, the command logs it and goes on with the rest. It exits with code 1 when anything failed.
- With Resend, the run stops after 3 sends fail in a row and prints `Stopped after 3 failed sends in a row`, so a failing provider can't use up the day's 50 sends. Resend's "already sent" answer is not a failure.
- The run stops itself after 9 minutes, under the job's 10. The people it had not reached count as failed, so the printed counts add up to the invited total.
- If one area's forecast can't be read, the email still goes: that area says so in one sentence. A missing or failed summary leaves the summary section out.
- More than 100 invited emails stops the run before anything is sent.

## The record of each run

The last thing a run does is store when it finished and whether it worked, for the owner's [Status section](admin-status.md) (MEDI-609). It worked when the exit code is 0, so a run that only waits for a forecast worked. If the record can't be written, the run logs a warning and its exit code stays the same.

## At most one a day

The job will run every 15 minutes, so it must never email anyone twice, even when two runs overlap (MEDI-172, [ADR-0090](../architecture/adr/0090-digest-sent-record-claimed-in-firestore.md)).

- Before sending, the run claims a sent record in Firestore for the person and the digest's date in America/Denver (`digestSent/{YYYY-MM-DD}_{SHA-256 of the email}`). Firestore creates a document only if none exists, so when two runs claim at once exactly one wins. The other skips that person and counts them as "already had today's".
- If the send fails, the run deletes the record, so the next run sends to that person.
- If the claim itself fails (Firestore down), the run skips that person rather than risk a second email.
- On a normal stop (SIGTERM or Ctrl-C) the run finishes the send it is in, or releases its claim if that send fails, then stops. A run killed outright in the middle of a send leaves it, so that person gets no digest that day.
- A new Denver date is a new record, so each person gets the next day's digest. Old records stay; each is a few bytes.
- Each run tries at most `-send-cap` sends (default 25, 1 to 100). At the cap it logs `digest: send cap reached; stopping this run`, prints it, and exits with code 1. The people it didn't reach have no record, so the next run sends to them.

## Waiting for the avalanche forecast

The digest carries the avalanche forecast for the day it describes, so it waits for one, but not past a cutoff (MEDI-173). It waits only for a center likely to publish this morning (MEDI-774).

- A person who already has today's sent record is skipped first: no lookup, not waiting.
- For each saved area the run asks the avalanche service (avalanche.org, or Avalanche Canada for a Canadian point) for the current forecast.
- A forecast is ready when it is the one for the digest's day in America/Denver: published by noon that day and expiring after noon. CAIC publishes about 16:30 the day before, so its forecast is ready at the 05:30 run. Yesterday's forecast, even if still in force at dawn, is not.
- When a center has not published today's forecast, the run waits for it only if its newest one is for the day before: published after noon two days before the digest's day, or later. So on Thursday it waits for a forecast published for Wednesday, and not for one published Monday.
- When the newest forecast is older than that, or the center has none, the run does not wait, and the note below does not name the area. Its block says `No new avalanche forecast since Mon, Dec 28.` (or `No avalanche forecast is published now.`), and the area is never quiet, so the block stays.
- When no area is waited for, the run sends.
- When one is not out, the run sends that person nothing and claims no sent record, so a later run tries again. The run counts them as "waiting".
- From the cutoff on (07:30 Denver by default), the run sends anyway. The email starts with `The avalanche forecast was not out yet for <areas>. Check your avalanche center before you go.` The run counts these as late. The note leaves out an area whose block says `Yesterday's avalanche forecast, still in force.` ([freshness lines](#freshness-lines), MEDI-781); it still names one with no room for a block, and one whose block says "for today" about a forecast that ends by noon in Denver, since a newer one was expected.
- An area with no forecast zone, or whose center is off-season, needs no forecast: no wait and no note.
- A lookup that fails (avalanche.org down) counts as not out: the run waits, then sends with the note, unless the read for the block then works and finds today's forecast.
- An area Medi can't look up (OpenStreetMap or the elevation source fails): before the cutoff the run looks up every area's point before it claims the day or reads any forecast. If one fails, it sends nothing and counts the person as waiting, so the next run tries again. Waiting costs no forecast calls. If a lookup works and the forecast then fails, the run gives its claim back and the person waits too; if the claim can't be given back, the person counts as failed. An area that fails all morning delays that person's email to the cutoff. From the cutoff on, it sends the areas it could read, and the email says `Medi could not read this area's forecast this morning` for the others. The run's log and closing line give the count (`2 areas could not be read and were sent with a note, past the cutoff.`).
- The cutoff is `MEDI_DIGEST_SCHEDULE_END` (`HH:MM`, default `07:30`), the same setting as the scheduler's last run, so the last run always sends. It is read in America/Denver, `00:00` is refused, and so is any other `MEDI_DIGEST_SCHEDULE_TIMEZONE`: the last run could then come before the cutoff. The first try is the scheduler's `MEDI_DIGEST_SCHEDULE_START` (default `05:30`; [digest schedule](digest-schedule.md)).

## Run it

With the local stack up (`docker compose up -d firebase-emulators mailpit`), an invited test account that has signed in and saved an area ([local-dev runbook](../runbooks/local-dev.md)), from `apps/api`:

```sh
MEDI_APP_ENVIRONMENT=local MEDI_APP_USERAGENT=https://example.org/contact \
  FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099 \
  go run ./cmd/digest -project demo-medi -avalanche-samples
```

The forecasts come from the same live sources as the API (Open-Meteo, avalanche.org, Avalanche Canada, NWS, Environment Canada, USGS, OpenStreetMap), so the command reads the API's settings: `MEDI_APP_USERAGENT` is required, and `MEDI_APP_ENVIRONMENT=local` lets it use the emulators. Each saved point costs one round of forecast calls per run, however many people saved it, within a cap of 60 points a run and 1,500 weighted Open-Meteo calls a UTC day for all digest runs together. That daily total is kept in Firestore (`digestOpenMeteoCalls/{YYYY-MM-DD}`), so the morning's 9 runs share it; if it can't be read or written, no Open-Meteo call is made. With `MEDI_ANTHROPIC_APIKEY` set it also makes missing summaries ([Summaries](#summaries)), which are real, paid Claude requests; without the key it sends only stored ones.

It prints, for example, `Sent 1 of 2 invited in project demo-medi through 127.0.0.1:1025; 1 had no saved areas, 0 had every area's daily email off, 0 already had today's, 0 waiting for a forecast, 0 failed.` A run past the cutoff that sent without a forecast adds `1 sent past the cutoff without an avalanche forecast, with a note.` Waiting is not a failure: the exit code stays 0. Run it again the same day and it sends nothing. To send again locally, delete the `digestSent` collection in the emulator UI at http://localhost:4000/firestore.

Flags: `-smtp` (default `127.0.0.1:1025`; only `127.0.0.1`, `localhost`, `::1` or `mailpit` are allowed), `-from` (default `Medi <digest@medi.local>`), `-send-cap` (default 25) and `-avalanche-samples`. `-smtp`, `-from` and `-avalanche-samples` are for a `demo-` project only. `-avalanche-samples` makes the last step, which [saves every zone's avalanche forecast](avalanche-history.md), read recorded answers; without it that step makes up to 200 live calls to avalanche.org and Avalanche Canada. A `demo-` project refuses `MEDI_RESEND_APIKEY`, so a local run never sends real mail.

Check the result in Mailpit's inbox at http://localhost:8025, or its API:

```sh
curl -s http://localhost:8025/api/v1/messages | jq '.messages[] | {To, Subject}'
```

## In prod

The prod Cloud Run job runs the same binary from the API image: `/app/digest -project <project id>`, every 15 minutes from 05:30 to 07:30 America/Denver. The job, schedule, service account and runbook steps are set up by hand, outside this repo's app code. There is no API route that starts a digest, and the command never calls the API.

For a project that is not `demo-` the command:

- reads Firestore (invites, saved areas, sent records, summaries, past days, the daily counts) and looks up Firebase Auth accounts with the job's service account token from the metadata server;
- sends through Resend, at most 50 a UTC day ([ADR-0088](../architecture/adr/0088-resend-mailer-with-a-firestore-daily-cap.md));
- builds every link from `MEDI_PUBLIC_URL`;
- reads the forecasts in its own process, as the API does.

Settings, all from the environment:

| Setting                 | Needed for a real project | What it is                                                                                                                   |
| ----------------------- | ------------------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| `MEDI_AUTH_PROJECTID`   | yes                       | The Firebase project; must be the same as `-project`                                                                         |
| `MEDI_RESEND_APIKEY`    | yes                       | The Resend API key (a secret)                                                                                                |
| `MEDI_DIGEST_FROM`      | yes                       | The sender, such as `Medi <digest@example.com>`                                                                              |
| `MEDI_PUBLIC_URL`       | yes                       | The portal's https address alone, no path; every link starts with it                                                         |
| `MEDI_APP_USERAGENT`    | yes                       | The User-Agent for the forecast sources                                                                                      |
| `MEDI_CAIC_OWNEREMAIL`  | no                        | Checked as the API checks it; not used since MEDI-472                                                                        |
| `MEDI_DIGEST_ALERTS`    | no                        | `off` leaves out the [alert check](avalanche-alerts.md), as prod does. Unset, the digest runs it; any other value is refused |
| `MEDI_PUSH_PRIVATEKEY`  | no                        | The key that signs phone notifications (a secret), for the alert check; without it only emails go. Prod doesn't set it here  |
| `MEDI_ANTHROPIC_APIKEY` | no                        | Claude's API key, for missing [summaries](#summaries) (a secret); without it only stored ones are sent                       |

It refuses `FIRESTORE_EMULATOR_HOST`, `FIREBASE_AUTH_EMULATOR_HOST`, `-smtp` and `-from`. A missing or bad setting sends nothing and exits 2 with a message that names the setting but not its value, such as `digest: set MEDI_DIGEST_FROM, the sender, such as Medi <digest@example.com>. Nothing was sent.` It prints `... in project <id> through Resend; ...`.

## Summaries

The email used to show only a summary the API had stored, so an area nobody opened since the last avalanche forecast had an old one or none. Now the run asks for each area's summary right before it sends (MEDI-782, [ADR-0313](../architecture/adr/0313-digest-makes-missing-summaries.md)), by the same rules as a page view ([shared summaries](shared-summaries.md)).

- **A usable stored summary costs nothing.** Otherwise Claude makes one, when the area's avalanche forecast is current or none is expected. It is stored, so the area's page shows it too.
- **One request at most for each summary a run.** People and places with the same forecast point and avalanche zone share it. A failed request is not repeated in the run.
- **Only for an email about to be sent.** A person who waits for an avalanche forecast, or for an area that could not be read, costs no request. Nor does an area with its email off. A quiet area does, though its summary shows only on its page.
- **At most 20 Claude requests a UTC day** for all runs together, inside the 40 that everything shares ([call budget](claude-call-budget.md)). They are counted in `digestSummaryCalls/{YYYY-MM-DD}`.
- **At most 4 minutes a run**, reading the last 7 days for the summaries included, and never the run's last minute. Emails can go out that much later.
- **A failure changes nothing else.** When Claude fails, a limit is reached or the answer fails its check, the email shows the stored summary if it is under 24 hours old and its avalanche forecast is still current, or no Summary section. The log says `a new summary was not made or not stored` with the reason, and the exit code stays the same.
- **Without `MEDI_ANTHROPIC_APIKEY`** the run logs once that it makes no new summaries, and sends the stored ones.

## The email

Subject `Your Medi areas`. It has an HTML part and a plain-text part, in the same order and with the same words; clients that can't show HTML show the text. Its first screen answers "where is it good and where is it dangerous" (MEDI-305, `docs/product/redesign.md`, "Daily email"). In this order:

1. **Overview table**, one row per area, by name from A to Z, ignoring case and accents: the order the Areas page opens in (MEDI-767). An area whose forecast failed keeps its place. On a phone each row is [a stacked block](#layout). It shows the same values as the area glance, the API answer behind the Areas page ([area-glance.md](area-glance.md), MEDI-638). A missing value is `–`, never 0. Each row has:
   - **Name**, a link to the area's page in Medi (Gmail drops links within an email, so the name does not link to the short block; with no portal address set it falls back to that in-page link).
   - **Danger** today and tomorrow, each the day's highest at any elevation as number and word, such as `Today 3 Considerable`, or `–` for a day with no current rating (off-season, expired, no zone, link only). US ratings carry no date, so a forecast from yesterday morning that is still valid gives its "tomorrow" as today and `–` for tomorrow; the area's block and the quiet line use the same day. The colour of the higher of the two is the row's left border. With neither day rated there is no colour.
   - **Warning** when the avalanche center has a warning in effect or Environment Canada or the National Weather Service (NWS) has a warning out, else `Avalanche watch` or `Special avalanche bulletin` when the center has one of those in effect (MEDI-165). These show even for a forecast that is link-only or expired.
   - **Rain or thaw note**, such as `Rain possible Thu afternoon`, only when the area has one.
   - **Good snow**, such as `Good snow: 9″ of dry snow by Friday, light wind`, only when the area meets the good-snow rule. A metric email writes its own sentence, with the same words, from the snow and day that come with it (`GoodSnowIn`, `GoodSnowDay`).
   - **Snow** for the next 24 hours, 3 days and 7 days: the models' average, such as `6″`, with the likely range (25% to 75% of the models) under it in smaller text, such as `4–8″`. The stacked block leaves the range out. Screen readers hear "6 inches" and "likely 4 to 8 inches" (MEDI-424).
   - **14-day snow**: the average alone, to the end of the forecast's 14th day ([how it is worked out](area-glance.md), MEDI-766). It is `–` when fewer than 2 models reach that far.
   - **Wind** today, in one line with no ranges, such as `14 mph, gusts 32 W at 2 PM`: the models' average daytime wind, then their average strongest gust of the day, where it comes from and when, in the area's time zone. These are the numbers in the Areas page's Wind columns (MEDI-640). The direction is one of 16 points, as in the block's weather lines; the page has 8. A missing part is left out, and the unit then follows the gust: `gusts 32 mph W at 2 PM`. With neither wind nor gust it is `–`.

   There is no freezing level column. In the plain-text part each row is the name and one line with the same values, such as `Danger today 3 Considerable, tomorrow 3 Considerable. Snow 24 h 0.3" (likely 0–0.6"), 3 days 6" (likely 4–8"), 7 days 9" (likely 7–11"), 14 days 14". Wind 14 mph, gusts 32 W at 2 PM. Rain possible Mon afternoon.` It writes inches with a straight double quote, since a plain-text mail app may lack the double prime.

2. The note naming areas whose avalanche forecast was not out yet, when the digest went past the cutoff without one. An area whose block says it has yesterday's forecast, or an older one, still in force, is not named. One whose "for today" forecast ends this morning is.
3. **One short block per area** that is not quiet, in the table's order (MEDI-472):
   - **Avalanche danger today**: one line per elevation band, top band first, such as `3 Considerable, above treeline`, with the danger colour beside the number and word. This is the only place the block states danger. With no current forecast (expired, off-season, no zone, link only, or the source failed), one sentence says so and no colour shows. Above the ratings, or that sentence, one line names each avalanche warning, watch or special bulletin in effect, such as `Avalanche watch in effect. Read it on the center's page, linked below.` Under that, a [freshness line](#freshness-lines) says which day the forecast is for and when it was issued. The email never quotes its text, so the line is the same when Medi couldn't read it.
   - **Reported avalanches** (MEDI-694): under the ratings, or the sentence in their place, one line such as `6 avalanches reported within 31 miles in the last 7 days. Largest size 2.5.` A single avalanche reads `1 avalanche reported … Size 2.` With none reported, or when Medi can't say, there is no line. It counts what Medi has stored from sources every account may see, never CAIC's, and adds no request ([avalanche activity](avalanche-activity.md#counts-for-the-areas-page-and-the-email)).
   - **Bottom line**: the center's bottom line (Avalanche Canada's highlights for a Canadian area), quoted as plain text after the API's sanitizer, cut at 400 characters at a word with a line saying it continues.
   - **Problems**: one line each, with likelihood and size in words, such as `Wind Slab: likely, small to large (size 1 to 2)`. Size 1 is small, 2 large, 3 very large, 4 and 5 historic; a half size takes the word above it.
   - The center, zone and expiry time in the area's time zone; a link to the center's forecast; and **Avalanche forecast in Medi**, a link to the area's forecast page at its avalanche section (`#avalanche`).
   - **Summary**: the area's AI summary, made from its current avalanche forecast ([how it is made or found](#summaries)), and when it was made. Left out when there is none.
   - **What Chris Tomer says**: the newest summary Medi has stored for the area ([which one](tomer-video-summary.md)): the takeaway, then its labelled lines (Storms, How much, Rest of the state, How sure he is, What changed, Wind and temperature), only those with content, as on the page. The label for the rest of the state names it, such as "Rest of Colorado", and that line shows once a state: from the newest video among the blocks that have it, and in the first of those. When the takeaway could not be checked, the lines come alone. Then the video's day and time, and its link. When the video is older than yesterday's, the block opens with "From his video of Mon, Dec 28. Medi has no newer summary for this area yet." When there is a newer video without a summary, a link names it and its day. Left out when nothing is stored, or when the video is over 7 days old.
   - **Weather**: today and the next 2 days, one line each, such as `Mon Dec 28: 2.0–9.0″ of snow (Light), gusts 35 to 52 mph from W`: the lowest and highest model, the word for the kind of snow, and the wind direction most models give. The word is the forecast page's for that day ([how it is picked](forecast-water-and-snow-math.md), MEDI-426); a day with under 0.5″ of average snow and no rain has none. The overview table shows neither the word nor a ratio. Under it, a link to the weather source's own page for the point: the NWS forecast for a US area, Environment Canada for a Canadian one. The email never shows a day past day 7 (`MaxEmailDays`), only the table's 14-day snow total goes further, and it makes no ensemble calls; tests guard both (MEDI-342, [days 8 to 14](long-range-chances.md)).
   - **Alerts**: every weather alert's title on one line, or a sentence when they could not be read or were not checked: Environment Canada's alerts for a Canadian area, the [NWS warnings and watches](us-weather-warnings.md) for a US one. An NWS avalanche warning is left out when the center's own is in effect. The Canadian text is in Medi; the US text is on the NWS forecast page linked under the weather.
   - **NWS Grand Junction forecast discussion in Medi**: a link to the area's forecast page at its discussion section (`#discussion`). It names the forecast office that wrote the area's discussion, by its code (`NWS GJT`) when the name isn't known (MEDI-882). When the discussion could not be read it says **Forecast discussion in Medi**; for a Canadian area, **Town forecast and alerts in Medi**.
   - **Open in Medi**: a link to the portal's forecast page for the point, built from `MEDI_PUBLIC_URL`. Unset means `http://localhost:3000` for a `demo-` project; a real project needs an https address. A value that is not an http or https address, or has a path, query or fragment, stops the run. Only `http` and `https` links are shown. With no portal address, the block has no links into Medi.
4. **Quiet areas**: one line, such as `Quiet today: Alta, Brighton.`, with the rule under it. An area is quiet when its forecast was read, its avalanche forecast for today is out or none is expected (no zone, off-season), it has no avalanche warning, watch or special bulletin and no Environment Canada alert or NWS warning or watch (and they could be read), every band is danger 2 or lower or has no rating, and the highest model's snow for the next 3 days is under 1 inch (not the average the table shows). Missing snow is not quiet. Neither is an area with an avalanche reported nearby in the last 7 days (MEDI-694), so its block and line show. A quiet area keeps its table row; with no portal address its name links to this line. The same rule holds for Canadian areas. The numbers are starting values, not Andy's.
5. **See all areas on the map**: a link to the portal's Areas page.

Medi's site needs sign-in, so a link into Medi opens the sign-in page first for a signed-out reader. The web app keeps the `#avalanche` or `#discussion` part through sign-in when JavaScript runs ([sign-in.md](sign-in.md)).

### Inches or metric

Each email is in its reader's units (MEDI-900, [how an account gets its units](unit-choice.md)). The examples on this page are in inches.

- **Which units.** The saved choice of the account with that email address. When several accounts share the address, the first one that has a choice decides, in the order Firebase Auth lists them. With no choice, the email is in metric when every area in it is in Canada, else in inches. An area with its email off doesn't count.
- **In metric**, snow is in centimetres and wind and gusts in km/h, in the HTML part, the plain-text part and the words screen readers hear: `14 cm` over `10–21 cm` and `23 km/h, gusts 51 W at 2 PM` in the table, `Mon Dec 28: 5–23 cm of snow (Light), gusts 57 to 84 km/h from W`, `Good snow: 23 cm of dry snow by Friday, light wind`. Centimetres are whole from 1 cm, with one decimal under it. The line over the table says `Snow in centimetres`.
- **The quiet rule is the same** in both: under 1 inch at the highest model. A metric email writes it as `under 2.5 cm`.
- **Not converted:** the AI summary, Chris Tomer's summary and the avalanche center's own words, which can still say inches.
- **When the units can't be read**, the email goes out in inches and the log says `could not read the units; writing the email in inches`, with the hashed recipient. The exit code stays the same.
- The run reads the units right before it asks for the summaries, so a person who waits costs no read. Two people who share an area share its forecast; only the writing differs.

### Freshness lines

Each block says when its sources are from (MEDI-781), so a reader can tell yesterday's from today's. The HTML and plain-text parts have the same words.

| Source             | Line                                                                                                           |
| ------------------ | -------------------------------------------------------------------------------------------------------------- |
| Avalanche forecast | `Avalanche forecast for today, issued yesterday 4:30 PM.` or `Yesterday's avalanche forecast, still in force.` |
| Chris Tomer        | `Chris Tomer, yesterday 9:08 AM.`                                                                              |
| AI summary         | `Made today 5:31 AM.`                                                                                          |

- "Today" and "yesterday" are the area's calendar days when the email is sent; an older time has its date, `Mon, Dec 28, 4:30 PM`. Never an age such as "13 hours ago", which goes wrong when the email is opened later.
- Times are in the area's time zone. If Medi doesn't know the zone they are in UTC and say so.
- A forecast is for the days whose noon, in the area's time zone, falls while it is in force. One with no noon in it, such as 8 PM to 8 AM, is for the date halfway through. The area page has the same rule. If Medi doesn't know the zone, noon is Denver's.
- A forecast for several days that ends this morning is older than yesterday's, so its line gives the date: `Avalanche forecast still in force, issued Thu, Dec 24, 4:00 PM.`
- The run [waits](#waiting-for-the-avalanche-forecast) by noon in Denver for every area, so it can still wait for a newer forecast when the line says "for today": for one that ends before noon, or between the area's noon and Denver's. The note at the top then names the area.
- A forecast that has run out keeps `No new avalanche forecast since Mon, Dec 28.` and gets no freshness line. Neither does a source with no published time.
- A quiet area has no block, so no lines ([ADR-0191](../architecture/adr/0191-digest-links-to-medi-for-full-text.md)). The area page has them, in [its own form](forecast-freshness.md).
- The rules are in `internal/digest/freshness.go`.

**No full text in the email.** Until MEDI-472 the email ended with a "Full forecasts" section: each area's full avalanche forecast, the NWS discussion, Environment Canada's town forecast and alert text, and CAIC's Regional Discussion for the named accounts, kept by Andy's 2025-12-25 decision (MEDI-8). Andy chose on 2026-12-30 to cut it and link to Medi instead ([ADR-0191](../architecture/adr/0191-digest-links-to-medi-for-full-text.md)), which replaces that decision. The steps that shrank that section to fit (`textSteps`) went with it.

The footer opens with **Choose what Medi sends you**, a link to the portal's Notifications page (`/notifications`), left out with no portal address (MEDI-586). It then credits Open-Meteo (CC BY 4.0) when at least one area has Open-Meteo weather, credits Environment Canada when any area has its alerts, even one whose block did not fit and whose row shows only `Warning`, credits and links each source of the avalanche reports counted in a block, and says danger and bottom lines are quoted from each center.

The table's snow, notes and danger are the [area glance](area-glance.md)'s (MEDI-293, MEDI-638), from the same code. The command builds the same today service the API's Areas page uses, over the forecast cache its weather service fills, and asks it after the area's summary bundle, so it reads the forecast just fetched, the one the block's Weather lines come from, and costs no Open-Meteo call. Only when that forecast failed does the glance try its own call, from a quarter of the digest's daily cap. When the glance fails, the row's snow shows dashes, with no rain, thaw or good-snow label, and the email still goes. The danger comes from the avalanche service the summary bundle asks (`avalanche.Glance`), asked right before the bundle, so one of the two is always served from the cache and it costs no call.

**Default elevation** (MEDI-652, [area elevations](area-elevations.md)): when the user picked a default elevation other than the place's own, the table's snow, rain or thaw note and good-snow label, and the block's Weather lines, are worked out at it. The point is still read once however many people saved it, and the run keeps that forecast until it ends, up to 60 points, since the Open-Meteo memory cache holds only 20. Each area's default is worked out from it (`cmd/digest/elevations.go`), with no Open-Meteo call. When it is out of range for the point, or the point has no forecast, that area's weather is all at the place's own elevation. Danger, gusts, alerts and the AI summary are the point's at every default, so the summary's snow can differ from the table's.

### Layout

The layout follows `design.md`: white ground, ink text, 1 px rules, the five danger colours only with a rating's number and word, Sofia Sans with system fonts as fallback, nothing smaller than 14 px. Styles are inline; a style sheet only adds the overview table's columns ([ADR-0767](../architecture/adr/0767-a-style-sheet-may-add-to-the-emails-inline-styles.md)). No element has a fixed width over 375 px, so it fits a phone; a test checks this. The email is light only.

The overview table has two forms (MEDI-767). Its text is 14 px, with the average snow at 16 px when stacked, and the danger colour is the row's 6 px left border, white in a row with no rating, so the names line up.

- **Stacked**, on a screen under 480 px: each area is a block. First its name with today's and tomorrow's danger and any warning, then `24 h 6″ · 3 d 13″ · 7 d 20″ · 14 d 31″`, then `Wind 14 mph, gusts 32 W at 2 PM`, then any rain, thaw or good-snow note. The likely ranges and the headings are hidden.
- **Columns**, from 480 px: area and danger, 24 h, 3 days, 7 days and 14 days, and wind with the notes. The name and wind columns each ask for 24% of the width, and their headings and ratings wrap, so the table fits at 480 px in Arial too.

The stacked form is the inline styles alone. The columns come from a small style sheet with one media query in the email's head. So a mail app that drops the style sheet or the media query, as Gmail does for some accounts, shows the stacked form at any width, with nothing to scroll sideways.

`apps/web/e2e/daily-email.spec.ts` draws two saved emails (`apps/api/internal/digest/testdata`) in Chromium, in inches and metric: at 320, 360 and 479 px with and without the style sheet, and at 480, 600 and 1280 px, at 480 px also in Arial and DejaVu Sans. It checks that nothing reaches past the screen, the stacked order and the columns. A Go test fails when the saved emails are not what the template writes; its comment has the command that rewrites them. No test opens a real mail app. Outlook on Windows ignores media queries and styles on table rows, so expect no rules between rows and no danger colour there; the number and word still show.

Example plain-text part, for Red Mountain Pass, Colorado (CAIC zone 2660), and a quiet Berthoud Pass, with made-up values from the tests:

```text
Your Medi areas
You have 2 saved areas in Medi.

Overview, A to Z
Snow in inches for the next 24 hours, 3 days, 7 days and 14 days: the models' average, then, where it shows, the likely range (the middle half of the models). Wind is today's daytime average, then the day's strongest gust. Danger is the day's highest at any elevation.

Berthoud Pass
Danger today 2 Moderate, tomorrow 1 Low. Snow 24 h 0.1" (likely 0–0.1"), 3 days 0.4" (likely 0.2–0.6"), 7 days 0.5" (likely 0.2–0.7"), 14 days –. Wind 9 mph, gusts 20 NW at 11 AM.

Red Mountain Pass
Danger today 3 Considerable, tomorrow 3 Considerable. Snow 24 h 0.3" (likely 0–0.6"), 3 days 6" (likely 4–8"), 7 days 9" (likely 7–11"), 14 days 14". Wind 14 mph, gusts 32 W at 2 PM. Rain possible Mon afternoon.

------------------------------------------------------------

Red Mountain Pass
Ouray County, Colorado

Avalanche danger today
Avalanche forecast for today, issued yesterday 5:30 PM.
3 Considerable, above treeline
3 Considerable, near treeline
2 Moderate, below treeline

Bottom line
Wind-drifted snow is building fresh slabs on easterly slopes.
Avoid steep slopes below ridgelines.

Problems
Wind Slab: likely, small to large (size 1 to 2)

CAIC, Northern San Juan. Expires Sun Dec 27, 4:00 PM MST.
Full forecast at CAIC
https://avalanche.state.co.us/
Avalanche forecast in Medi
https://medi.example/forecast?latitude=37.8989&longitude=-107.7128#avalanche

Summary
Snow arrives tonight, but models disagree: 2 to 9 inches by Monday.
Written by AI from the forecasts. Read the avalanche center's forecast before you go.

Weather
Today: no snow, gusts 18 to 31 mph from SW
Mon Dec 28: 2.0–9.0" of snow (Light), gusts 35 to 52 mph from W
Tue Dec 29: 0.5–1.2" of snow
NWS forecast
https://forecast.weather.gov/MapClick.php?lat=37.8989&lon=-107.7128

NWS Grand Junction forecast discussion in Medi
https://medi.example/forecast?latitude=37.8989&longitude=-107.7128#discussion

Open in Medi
https://medi.example/forecast?latitude=37.8989&longitude=-107.7128

------------------------------------------------------------

Quiet today: Berthoud Pass.
No warning or alert, danger 2 Moderate or lower or no rating, and under 1 inch of snow in the next 3 days.

------------------------------------------------------------

See all areas on the map
https://medi.example/areas

------------------------------------------------------------

Choose what Medi sends you
https://medi.example/notifications

Weather data by Open-Meteo.com, CC BY 4.0
https://open-meteo.com/
https://creativecommons.org/licenses/by/4.0/
Avalanche danger and bottom lines are quoted from each avalanche center.
```

### Size

Gmail clips a message over about 102 KB. A typical email is far under. The worst case is 25 busy areas (no quiet ones), each with every text at its limit, a 60-character name, both notes in its row and 6 problems: then the blocks end before the HTML part reaches 100 KB, and one line after the last block names the rest, such as `No room in this email for Area 24, Area 25. Their rows above have today's danger and snow. Open each in Medi for the rest.` Every area keeps its table row. A test builds that case for US and Canadian areas: the HTML stays under 100 KB with 7 blocks (6 for Canadian areas in metric), and both parts stay under the mailers' 192 KB. With three such areas every block stays.

## Forecasters' own words (MEDI-178)

The email no longer quotes the NWS discussion, Environment Canada's town forecast and alert text, or CAIC's Regional Discussion (MEDI-472). A block still carries its alerts' titles, and a failed alert read says so and points to weather.gc.ca, or weather.gov for a US area; it never reads as "no alerts". The NWS discussion and town forecast still come with each area's summary bundle, at no call of the digest's own, and only choose the discussion link's words. The digest no longer reads CAIC's Regional Discussion at all ([ADR-0191](../architecture/adr/0191-digest-links-to-medi-for-full-text.md)).

## Code

- `apps/api/internal/digest`: who gets an email, about which areas (`areasFor`) and when (the avalanche wait and cutoff), and the email's two parts (`template.go`): the overview table, the short blocks, the quiet areas and the size limit. Owns the ports.
- `apps/api/internal/digest/authaccounts`: finds the user IDs for an email in Firebase Auth, or its emulator for a `demo-` project.
- `apps/api/internal/digest/firestoreopenmeteo`: the digest's daily Open-Meteo total in Firestore.
- `apps/api/internal/digest/smtpmail`: sends over SMTP to Mailpit, as `multipart/alternative` when there is HTML.
- `apps/api/internal/digest/firestoresent`: claims and releases the sent records in Firestore.
- `apps/api/cmd/digest/areas.go`: adapts the saved areas to the digest's `Areas` port, and the stored choice of units with the rule in `internal/units` to its `Units` port (`recipientUnits`).
- `apps/api/cmd/digest/avalanche.go`: adapts `internal/avalanche` to the digest's `AvalancheSource` port.
- `apps/api/cmd/digest`: the command; reads the invite list and saved areas, each with its daily email choice, through the existing Firestore adapters, and adapts `summary.Builder` and the shared `summary.Service` (`summaries.go`) to the digest's `Conditions` port (`forecasts.go`, which also maps the bundle's avalanche text to the full forecast and the problems, and the area glance to the overview table's snow, wind, notes and danger).

Security: [docs/security/daily-digest.md](../security/daily-digest.md).
