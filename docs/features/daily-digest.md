# Daily digest

A Go command sends each invited user with at least one saved area one email. It opens with a table of all the user's areas, then a short block per area, then every area's full forecast text, laid out for a phone (MEDI-305). Against a `demo-` project it runs on the local stack and delivers to Mailpit, the local test inbox; against the real project it runs as a Cloud Run job and sends through Resend (MEDI-204, [ADR-0103](../architecture/adr/0103-digest-runs-against-the-real-project-as-a-cloud-run-job.md); MEDI-170, [ADR-0081](../architecture/adr/0081-plain-digest-command-over-smtp-to-mailpit.md); MEDI-174, [ADR-0094](../architecture/adr/0094-digest-html-with-forecasts-and-stored-summaries.md)).

## Who gets an email

- Exactly one email per invited email address that has at least one saved area. Two sign-in accounts with the same email share one email.
- An invited user with no saved areas, or who never signed in, gets nothing.
- A user who still has saved areas but whose email was removed from the invite list gets nothing.
- If the account lookup, the areas read or the send fails for one person, the command logs it and goes on with the rest. It exits with code 1 when anything failed.
- With Resend, the run stops after 3 sends fail in a row and prints `Stopped after 3 failed sends in a row`, so a failing provider can't use up the day's 50 sends. Resend's "already sent" answer is not a failure.
- The run stops itself after 9 minutes, under the job's 10. The people it had not reached count as failed, so the printed counts add up to the invited total.
- If one area's forecast can't be read, the email still goes: that area says so in one sentence. A missing or unreadable summary leaves the summary section out.
- More than 100 invited emails stops the run before anything is sent.

## At most one a day

The job will run every 15 minutes, so it must never email anyone twice, even when two runs overlap (MEDI-172, [ADR-0090](../architecture/adr/0090-digest-sent-record-claimed-in-firestore.md)).

- Before sending, the run claims a sent record in Firestore for the person and the digest's date in America/Denver (`digestSent/{YYYY-MM-DD}_{SHA-256 of the email}`). Firestore creates a document only if none exists, so when two runs claim at once exactly one wins. The other skips that person and counts them as "already had today's".
- If the send fails, the run deletes the record, so the next run sends to that person.
- If the claim itself fails (Firestore down), the run skips that person rather than risk a second email.
- On a normal stop (SIGTERM or Ctrl-C) the run finishes the send it is in, or releases its claim if that send fails, then stops. A run killed outright in the middle of a send leaves it, so that person gets no digest that day.
- A new Denver date is a new record, so each person gets the next day's digest. Old records stay; each is a few bytes.
- Each run tries at most `-send-cap` sends (default 25, 1 to 100). At the cap it logs `digest: send cap reached; stopping this run`, prints it, and exits with code 1. The people it didn't reach have no record, so the next run sends to them.

## Waiting for the avalanche forecast

The digest carries the avalanche forecast for the day it describes, so it waits for one, but not past a cutoff (MEDI-173).

- A person who already has today's sent record is skipped first: no lookup, not waiting.
- For each saved area the run asks the avalanche service (avalanche.org, or Avalanche Canada for a Canadian point) for the current forecast.
- A forecast is ready when it is the one for the digest's day in America/Denver: published by noon that day and expiring after noon. CAIC publishes about 16:30 the day before, so its forecast is ready at the 05:30 run. Yesterday's forecast, even if still in force at dawn, is not.
- When every area's forecast is ready, the run sends.
- When one is not out, the run sends that person nothing and claims no sent record, so a later run tries again. The run counts them as "waiting".
- From the cutoff on (07:30 Denver by default), the run sends anyway. The email starts with `The avalanche forecast was not out yet for <areas>. Check your avalanche center before you go.` The run counts these as late.
- An area with no forecast zone, or whose center is off-season, needs no forecast: no wait and no note.
- A lookup that fails (avalanche.org down) counts as not out: the run waits, then sends with the note.
- An area Medi can't look up (OpenStreetMap or the elevation source fails): before the cutoff the run looks up every area's point before it claims the day or reads any forecast. If one fails, it sends nothing and counts the person as waiting, so the next run tries again. Waiting costs no forecast calls. If a lookup works and the forecast then fails, the run gives its claim back and the person waits too; if the claim can't be given back, the person counts as failed. An area that fails all morning delays that person's email to the cutoff. From the cutoff on, it sends the areas it could read, and the email says `Medi could not read this area's forecast this morning` for the others. The run's log and closing line give the count (`2 areas could not be read and were sent with a note, past the cutoff.`).
- The cutoff is `MEDI_DIGEST_SCHEDULE_END` (`HH:MM`, default `07:30`), the same setting as the scheduler's last run, so the last run always sends. It is read in America/Denver, `00:00` is refused, and so is any other `MEDI_DIGEST_SCHEDULE_TIMEZONE`: the last run could then come before the cutoff. The first try is the scheduler's `MEDI_DIGEST_SCHEDULE_START` (default `05:30`; [digest schedule](digest-schedule.md)).

## Run it

With the local stack up (`docker compose up -d firebase-emulators mailpit`), an invited test account that has signed in and saved an area ([local-dev runbook](../runbooks/local-dev.md)), from `apps/api`:

```sh
MEDI_APP_ENVIRONMENT=local MEDI_APP_USERAGENT=https://example.org/contact \
  FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099 \
  go run ./cmd/digest -project demo-medi
```

The forecasts come from the same live sources as the API (Open-Meteo, avalanche.org, Avalanche Canada, NWS, Environment Canada, USGS, OpenStreetMap), so the command reads the API's settings: `MEDI_APP_USERAGENT` is required, and `MEDI_APP_ENVIRONMENT=local` lets it use the emulators. Each saved point costs one round of forecast calls per run, however many people saved it, within a cap of 60 points a run and 1,500 weighted Open-Meteo calls a UTC day for all digest runs together. That daily total is kept in Firestore (`digestOpenMeteoCalls/{YYYY-MM-DD}`), so the morning's 9 runs share it; if it can't be read or written, no Open-Meteo call is made. It reads stored summaries and never calls Claude.

It prints, for example, `Sent 1 of 2 invited in project demo-medi through 127.0.0.1:1025; 1 had no saved areas, 0 already had today's, 0 waiting for a forecast, 0 failed.` A run past the cutoff that sent without a forecast adds `1 sent past the cutoff without an avalanche forecast, with a note.` Waiting is not a failure: the exit code stays 0. Run it again the same day and it sends nothing. To send again locally, delete the `digestSent` collection in the emulator UI at http://localhost:4000/firestore.

Flags: `-smtp` (default `127.0.0.1:1025`; only `127.0.0.1`, `localhost`, `::1` or `mailpit` are allowed), `-from` (default `Medi <digest@medi.local>`) and `-send-cap` (default 25). `-smtp` and `-from` are for a `demo-` project only. A `demo-` project refuses `MEDI_RESEND_APIKEY`, so a local run never sends real mail.

Check the result in Mailpit's inbox at http://localhost:8025, or its API:

```sh
curl -s http://localhost:8025/api/v1/messages | jq '.messages[] | {To, Subject}'
```

## In prod

The prod Cloud Run job runs the same binary from the API image: `/app/digest -project <project id>`, every 15 minutes from 05:30 to 07:30 America/Denver. The job, schedule, service account and runbook steps are set up by hand, outside this repo's app code. There is no API route that starts a digest, and the command never calls the API.

For a project that is not `demo-` the command:

- reads Firestore (invites, saved areas, sent records, summaries, the two daily counts) and looks up Firebase Auth accounts with the job's service account token from the metadata server;
- sends through Resend, at most 50 a UTC day ([ADR-0088](../architecture/adr/0088-resend-mailer-with-a-firestore-daily-cap.md));
- builds every link from `MEDI_PUBLIC_URL`;
- reads the forecasts in its own process, as the API does.

Settings, all from the environment:

| Setting                 | Needed for a real project | What it is                                                           |
| ----------------------- | ------------------------- | -------------------------------------------------------------------- |
| `MEDI_AUTH_PROJECTID`   | yes                       | The Firebase project; must be the same as `-project`                 |
| `MEDI_RESEND_APIKEY`    | yes                       | The Resend API key (a secret)                                        |
| `MEDI_DIGEST_FROM`      | yes                       | The sender, such as `Medi <digest@example.com>`                      |
| `MEDI_PUBLIC_URL`       | yes                       | The portal's https address alone, no path; every link starts with it |
| `MEDI_APP_USERAGENT`    | yes                       | The User-Agent for the forecast sources                              |
| `MEDI_CAIC_OWNEREMAIL`  | no                        | Read as the API reads it                                             |
| `MEDI_ANTHROPIC_APIKEY` | no                        | Not used: the digest reads stored summaries and never calls Claude   |

It refuses `FIRESTORE_EMULATOR_HOST`, `FIREBASE_AUTH_EMULATOR_HOST`, `-smtp` and `-from`. A missing or bad setting sends nothing and exits 2 with a message that names the setting but not its value, such as `digest: set MEDI_DIGEST_FROM, the sender, such as Medi <digest@example.com>. Nothing was sent.` It prints `... in project <id> through Resend; ...`.

## The email

Subject `Your Medi areas`. It has an HTML part and a plain-text part, in the same order and with the same words; clients that can't show HTML show the text. Its first screen answers "where is it good and where is it dangerous" (MEDI-305, `docs/product/redesign.md`, "Daily email"). In this order:

1. **Overview table**, one row per area, the most 7-day snow first (the highest model's total, then the lowest's, then the name; an area with no 7-day snow, or whose forecast failed, comes last). Each row has the area's name, a link to the area's page in Medi (Gmail drops links within an email, so the name does not link to the short block; with no portal address set it falls back to that in-page link), with its short block further down; today's highest danger as number and word with its colour, or `–` when there is no current rating (off-season, expired, no zone); snow for the next 24 hours, 3 days and 7 days as lowest to highest model in inches with the inch mark once after the range, such as `2–9″`, read to screen readers as "2 to 9 inches" (MEDI-424); the peak gust over the next 24 hours in mph with its direction, such as `45 WNW`; and `Warning` when the avalanche center attached a warning to a current forecast or Environment Canada has a warning out. A missing value is `–`. In the plain-text part each row is two lines, such as `Danger today 3 Considerable. Snow 24 h 0–0.6", 3 days 2–9", 7 days 6–12". Gust 45 WNW.` The plain-text part writes inches with a straight double quote, since a plain-text mail app may lack the double prime. A row reads on its own where a mail app ignores the in-email link.
2. The note naming areas whose avalanche forecast was not out yet, when the digest went past the cutoff without one.
3. **One short block per area**, in the table's order:
   - **Avalanche danger today**: one line per elevation band, top band first, such as `3 Considerable, above treeline`, with the danger colour beside the number and word. This is the only place the block states danger. With no current forecast (expired, off-season, no zone, link only, or the source failed), one sentence says so and no colour shows.
   - **Bottom line**: the center's bottom line (Avalanche Canada's highlights), quoted as plain text after the API's sanitizer, cut at 1,200 characters with a line saying it continues.
   - **Problems**: each problem with its likelihood and size in words, such as `Wind Slab: likely, small to large (size 1 to 2)`. Size 1 is small, 2 large, 3 very large, 4 and 5 historic; a half size takes the word above it.
   - The center, zone and expiry time in the area's time zone, and a link to the center's forecast.
   - **Summary**: the stored AI summary, under 24 hours old and made from the same, still current avalanche forecast. Left out when there is none.
   - **Weather**: today and the next 2 days, one line each, such as `Mon Dec 28: 2.0–9.0″ of snow, gusts 35 to 52 mph from W`: the lowest and highest model, and the wind direction most models give. Under it, a link to the weather source's own page for the point: the NWS forecast for a US area, Environment Canada for a Canadian one. The email never shows a day or total past day 7 (`MaxEmailDays`), and makes no ensemble calls; tests guard both (MEDI-342, [days 8 to 14](long-range-chances.md)).
   - **Alerts**: every Environment Canada alert's title on one line, or a sentence when they could not be read. Their text is in the full forecasts.
   - **Open in Medi**: a link to the portal's forecast page for the point, built from `MEDI_PUBLIC_URL`. Unset means `http://localhost:3000` for a `demo-` project; a real project needs an https address. A value that is not an http or https address, or has a path, query or fragment, stops the run. Only `http` and `https` links are shown.
4. **See all areas on the map**: a link to the portal's Areas page.
5. **Full forecasts**: for each area that has any, its full avalanche forecast (below), its Environment Canada alerts and town forecast, and any note that its discussion is missing; then each NWS office's discussion once (MEDI-178, below). Andy keeps the full text in the email (2025-12-25 decision, MEDI-8).

The footer credits Open-Meteo (CC BY 4.0) when at least one area shows Open-Meteo weather, and says danger, key messages and forecast text are quoted from each center.

The table's snow and gust are the [area glance](area-glance.md)'s numbers (MEDI-293). The command builds the same today service the API's Areas page uses, over the forecast cache its weather service fills, and asks it after the area's summary bundle, so it reads the forecast just fetched and costs no Open-Meteo call. Only when that forecast failed does the glance try its own call, from a quarter of the digest's daily cap. When the glance fails, the row shows dashes and the email still goes.

### Full avalanche forecast

- It shows only with a current forecast, the same rule as the danger rating. An expired, missing, off-season or link-only forecast gets no full text: the short block's one sentence says why.
- It starts with when the forecast was published and when it expires, in the area's time zone, such as `Published Sat Dec 26, 5:30 PM MST. Expires Sun Dec 27, 4:00 PM MST.`
- Then, in this order, each part the center gave: danger by elevation for each day it rates, the bottom line, confidence, each problem (likelihood, size, where, then its discussion), the forecast discussion, the other summaries (such as the snowpack summary), warnings and notes, travel advice and the center's message.
- The bottom line is left out when the short block already quoted it whole.
- The text is the summary bundle's: it went through the API's sanitizer, which drops script and style content and every tag, and was cut at the bundle's limits (4,000 characters a text, 1,500 a problem, 6 problems). When something was cut, a line says the center's message continues on its page.
- For a CAIC zone, a Regional Discussion line links to https://avalanche.state.co.us/. Only the emails to the accounts in `MEDI_CAIC_OWNEREMAIL` quote CAIC's Regional Discussion itself (ADR-0144, MEDI-177).
- Size: Gmail clips a message over about 102 KB. Each area's full text is cut at 12,000 characters, and all areas share 36,000: each gets an even share, and what a short forecast leaves goes to the areas after it. If the HTML part would still reach 100 KB, the email tries 24,000, 12,000, 6,000, then times and ratings only, then leaves the full avalanche forecasts out, and last leaves the whole "Full forecasts" section out with one sentence saying so. Every step shortens only that section: the overview table and the short blocks always stay whole, and a test checks each step keeps them byte for byte. A test builds three areas with every text at its limit and checks the HTML stays under 100 KB without shrinking. With 25 areas at their limits the table and the blocks alone pass 100 KB, so Gmail may clip the end; both parts stay under the mailers' 192 KB.

The layout follows `design.md`: white ground, ink text, 1 px rules, the five danger colours only beside a rating, Sofia Sans with system fonts as fallback, nothing smaller than 14 px. Styles are inline. No element has a fixed width over 375 px, so it fits a phone; a test checks this. The email is light only.

The overview is an HTML table with inline styles and the `width` attribute, which Gmail, Apple Mail and Outlook keep. It has five columns (area with danger and warning, 24 h, 3 days, 7 days, gust) at 14 px. Snow shows in whole inches, or tenths under 1 inch, so each cell is short, and every cell can wrap: names anywhere, ranges after the dash. A test can't open a mail app, so it estimates each column's narrowest width from its longest word at 0.6 em a character and checks the columns fit the 288 px a 320 px screen leaves inside the email's padding (about 275 px). Outlook on Windows draws no rule between rows.

Example plain-text part, for Red Mountain Pass, Colorado (CAIC zone 2660), with made-up values from the tests:

```text
Your Medi areas
You have 1 saved area in Medi.

Overview, most snow in 7 days first
Snow in inches for the next 24 hours, 3 days and 7 days, lowest to highest model. Peak gust in mph over the next 24 hours.

Red Mountain Pass
Danger today 3 Considerable. Snow 24 h 0–0.6", 3 days 2–9", 7 days 6–12". Gust 45 WNW.

------------------------------------------------------------

Red Mountain Pass
Ouray County, Colorado

Avalanche danger today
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

Summary
Snow arrives tonight, but models disagree: 2 to 9 inches by Monday.
Written by AI from the forecasts. Read the avalanche center's forecast before you go.

Weather
Today: no snow, gusts 18 to 31 mph from SW
Mon Dec 28: 2.0–9.0" of snow, gusts 35 to 52 mph from W
Tue Dec 29: 0.5–1.2" of snow

Open in Medi
https://medi.example/forecast?latitude=37.8989&longitude=-107.7128

------------------------------------------------------------

See all areas on the map
https://medi.example/areas

------------------------------------------------------------

Full forecasts

Red Mountain Pass

Full avalanche forecast
Published Sat Dec 26, 5:30 PM MST. Expires Sun Dec 27, 4:00 PM MST.

Danger by elevation
Sun Dec 27
3 Considerable, above treeline
3 Considerable, near treeline
2 Moderate, below treeline

Problem 1: Wind Slab
Likelihood: Likely.
Size: 1 to 2.
Where: NE, above treeline; E, near treeline.
Strong west wind moved new snow onto lee slopes.

Regional Discussion
CAIC writes a longer Regional Discussion on its site.
Regional Discussion at CAIC
https://avalanche.state.co.us/
```

## Forecasters' own words (MEDI-178)

- A US area adds the full latest NWS area forecast discussion for its office, with its issue time in the area's time zone. Areas in the same office share one copy, shown once at the end of the full forecasts with a "Used for" line. A discussion past 12,000 characters is cut and says so.
- A Canadian area adds Environment Canada's town forecast (with its issue time) and any active alerts to the full forecasts, in place of a discussion; its short block carries the alerts' titles. A failed alert read says so and points to weather.gc.ca; it never reads as "no alerts". The footer then carries the credit Environment Canada's licence asks for.
- A discussion or town forecast that comes without any text shows a sentence saying so. Cut text says where the rest is.
- Gmail clips a long email, so when it would pass 100 KB, Compose shortens the forecasters' text in steps (`textSteps` in `template.go`): the full avalanche forecasts first, then the discussions, town forecasts and alerts, then the whole section. Every alert's title always stays in the short blocks, whatever the number of areas.
- The text is the bundle's already-sanitized plain text. The HTML part escapes it again.

## Code

- `apps/api/internal/digest`: who gets an email and when (the avalanche wait and cutoff), and the email's two parts (`template.go`): the overview table, the short blocks, the full text and its size budget. Owns the ports.
- `apps/api/internal/digest/authaccounts`: finds the user IDs for an email in Firebase Auth, or its emulator for a `demo-` project.
- `apps/api/internal/digest/firestoreopenmeteo`: the digest's daily Open-Meteo total in Firestore.
- `apps/api/internal/digest/smtpmail`: sends over SMTP to Mailpit, as `multipart/alternative` when there is HTML.
- `apps/api/internal/digest/firestoresent`: claims and releases the sent records in Firestore.
- `apps/api/cmd/digest/avalanche.go`: adapts `internal/avalanche` to the digest's `AvalancheSource` port.
- `apps/api/cmd/digest`: the command; reads the invite list and saved areas through the existing Firestore adapters, and adapts `summary.Builder` and `summary.Latest` to the digest's `Conditions` port (`forecasts.go`, which also maps the bundle's avalanche text to the full forecast and the problems, and the area glance to the overview table's snow and gust).

Security: [docs/security/daily-digest.md](../security/daily-digest.md).
