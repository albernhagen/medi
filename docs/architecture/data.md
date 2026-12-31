**Firestore** (only the Firestore emulator today, project `demo-medi`; the prod database comes with the first deploy). The Go API reads and writes it over Firestore's REST API. `firestore.rules` deny every client, so browsers never touch it.

- `invites`: the invite list of emails allowed to sign in. Written by the API for the owner (ADR-0149) and by the `invite` command, read by the API on signed-in requests (a yes is remembered 60 seconds, a no 5 seconds).
- `users/{uid}/areas/{areaId}`: each user's saved areas (name and point), at most 25 per user. The limit is checked in a transaction.
- `claudeCalls/{YYYY-MM-DD}`: the day's count of Claude requests, so the daily cap holds across restarts and instances.
- `digestSent/{date}_{email hash}`: a record claimed before each digest, so each person gets at most one a day (date in America/Denver, ADR-0090).
- `digestSends/{YYYY-MM-DD}`: the day's count of emails sent through Resend, for its daily cap (ADR-0088). Digests and welcome emails share it.
- `welcomeSends/{YYYY-MM-DD}`: the day's count of welcome emails, at most 20 (ADR-0149).
- `summaries/{shareKey}`: one stored AI summary per forecast point, time zone and avalanche zone, with a hash of its inputs. It is replaced when the inputs change and the stored one is at least 6 hours old, or sooner when a new day starts or its avalanche forecast expires or is replaced. It holds no avoid list: that is built from the center's forecast when the summary is served.
- `videoTranscripts/{videoId}`: a transcript of each Chris Tomer video, and `geminiCalls/{YYYY-MM-DD}`, the day's Gemini requests (ADR-0146).
- `videoSummaries/{videoId}-{place hash}`: what one video says for one county, written once; an empty text means it says nothing, or that two answers could not be used. `videoSummaryRuns/{videoId}` holds a hash of the saved points the job wrote that video for, so later runs look up no places. `videoSummaryCalls/{YYYY-MM-DD}` counts the Claude requests made for them, at most 15 a day, which `claudeCalls` counts too (ADR-0189).
- `forecastRecords/{point}_{date}`: what each model forecast for one saved point (rounded to 0.01 degrees) on one date, as daily water and snow for up to 15 days. The `forecastcheck` job writes them from the saved forecasts. They never expire (ADR-0167).
- `stationSnowWater/{network}_{stationId}_{date}`, such as `AB_05BB803_2026-12-30`: the water standing in the snow at one Alberta station on one day (`waterMm`), when the station read it (`readAt`, dated in Mountain Standard Time) and when Medi saved it (`recordedAt`). The digest job writes it, because the province publishes only 5 days; `GET /snow/season` reads a season by document ID. It is the only copy and never expires. `measuredWater` is separate: it holds daily gains (ADR-0204).
- `waterFactors/{point}`: one saved point's water factor per weather model (measured water over forecast water, 0.8 to 2.0), its station and period. Worked out from the nightly forecast scores and replaced each run; removed when the point no longer qualifies, but never because the scores list is empty (ADR-0209). When the list has locations but none has fresh scores, a point's factors are kept for at most 30 days after its last scored day (ADR-0208).

**Firebase Auth** holds user accounts (its emulator today). The web server keeps no session itself: the browser holds the Firebase ID token (`medi_session`, at most an hour) and Firebase's refresh token (`medi_refresh`, 30 days after last use), both in HttpOnly cookies ([ADR-0223](adr/0223-session-renewal-with-a-refresh-cookie.md)).

**In-memory state in the API** (lost on restart):

- Location: elevation and place name per point, kept 30 days (a fallback elevation 1 hour, a failure 1 minute).
- Open-Meteo forecast and ensemble answers, kept an hour, with stale answers served up to 6 hours. The daily Open-Meteo call count is also kept in memory.
- Avalanche forecasts, NWS discussions, Environment Canada forecasts, Avalanche Canada public reports (refreshed at most every 30 minutes) and CAIC's Regional Discussion.
- SNOTEL: the station list for 24 hours, one station's depth for an hour.
- Per-user request counts for the rate limit. They are correct only with one API instance (ADR-0093).

**Browser:** the light/dark choice is kept in localStorage.

**Terraform state** will live in the Cloud Storage bucket `<project-id>-tfstate` (ADR-0082).

Local email goes only to Mailpit, which keeps it on the developer's machine.
