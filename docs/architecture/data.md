**Firestore** (the emulator on a developer machine, project `demo-medi`; the prod project's database in the cloud). Only Medi's own services reach it: the API and its jobs and commands. `firestore.rules` deny every client, so browsers never touch it.

Every collection is listed here, one line each. A new collection gets its line here, not in `firestore.rules`.

- `invites`: the emails allowed to sign in. Written by the API for the owner and by the `invite` command; read by the API on signed-in requests (a yes is remembered 60 seconds, a no 5 seconds) (ADR-0066, ADR-0149). `lastUsedOn` is the UTC day the person last used Medi, kept so the owner can see whether an invite worked and who no longer uses it. It holds one day, with no time, page, place or history. The API writes it at most about once a day per person; empty means not used yet, and a missing field means no record. Removing the person deletes it with the rest of their entry (ADR-0229).
- `users/{uid}`: one document per user with saved areas or devices; `areasChangedAt` makes two saves at once conflict. Written by the API (ADR-0067).
- `users/{uid}/areas/{areaId}`: a user's saved areas (name, point, the elevations followed and, when it isn't the place's own, the default one), at most 25, checked in a transaction. `alertChoices` holds the alert choices the person changed from the defaults: email or phone for each alert type, the danger level and the inches of snow. Deleting the area deletes them. Written by the API (ADR-0067, ADR-0250, ADR-0264).
- `users/{uid}/devices/{hash}`: a phone or computer that signed up for notifications, at most 10 a person, checked in a transaction. The ID is the hex SHA-256 of the endpoint. It holds the endpoint and the device's two keys, which together let Medi send to it, a label, when it was added and when a notification was last taken. Deleted by its owner, or when the push server says it is gone. Written by the API, the only reader too (ADR-0251). Saving one also sets `devicesChangedAt` on `users/{uid}`.
- `users/{uid}/pushSends/{YYYY-MM-DD}`: the notifications sent to one person that day, at most 200. Written by the API (ADR-0251).
- `places/{placeId}`: one named point that saved areas point at, shared by all users. Written by the API, the only reader too (ADR-0135).
- `summaries/{shareKey}`: one AI summary per forecast point, time zone and avalanche zone, with a hash of its inputs. It is replaced when the inputs change and it is at least 6 hours old, or sooner when a new day starts or its avalanche forecast expires or is replaced. It holds no avoid list: that is built from the center's forecast when served. Written by the API and the digest job (ADR-0084, ADR-0313).
- `summaryDays/{shareKey}_{YYYY-MM-DD}`: a copy of the last AI summary made for one share key on one date in the area's time zone, with its ride and avoid suggestions as shown then, the hash of its inputs and when it was made. Never expires. Nothing reads the text yet. Written by the API and the digest job (ADR-0254, ADR-0313).
- `summaryPoints/{point}_{YYYY-MM-DD}`, such as `3790_-10771_2026-12-07`: a day with a copy in `summaryDays` for one point (rounded to 0.01 degrees), with the share key of the last one. Never expires. Written with the copy; `GET /history` reads which dates have one (ADR-0290).
- `regionalDiscussions/{regionId}_{YYYY-MM-DD}`: CAIC's Regional Discussion for one region and the day it was issued (America/Denver), with its title, issue and expiry times, sanitised text and when Medi saved it. Never expires. Only the accounts `MEDI_CAIC_OWNEREMAIL` names may read it, and no page does yet. Written by the API when it fetches the live text (ADR-0257).
- `claudeCalls/{YYYY-MM-DD}`: the day's Claude requests, so the daily cap holds across restarts and instances. Written by the API, the video job and the digest job (ADR-0079).
- `digestSummaryCalls/{YYYY-MM-DD}`: the day's Claude requests made by the digest job, at most 20, which `claudeCalls` counts too. Written by the digest job (ADR-0313).
- `openMeteoAnswers/{sha256}`: saved Open-Meteo forecast answers. Written by the API, the digest job and the `benchmark` command (ADR-0115).
- `apiOpenMeteoCalls/{YYYY-MM-DD}`: the API's Open-Meteo calls for the day. Written by the API (ADR-0115).
- `digestOpenMeteoCalls/{YYYY-MM-DD}`: the day's Open-Meteo calls across all digest runs. Written by the digest job (ADR-0103).
- `backfillOpenMeteoCalls/{YYYY-MM-DD}`: the backfill's share of the digest's calls for the day. Written by the digest job (ADR-0182).
- `digestSent/{date}_{email hash}`: claimed before each digest, so each person gets at most one a day (date in America/Denver). Written by the digest job (ADR-0090).
- `digestSends/{YYYY-MM-DD}`: the day's emails sent through Resend, for its daily cap; digests and welcome emails share it. Written by the digest job and the API (ADR-0088).
- `welcomeSends/{YYYY-MM-DD}`: the day's welcome emails, at most 20. Written by the API (ADR-0149).
- `jobRuns/{job}`: when the last run of the morning email, the forecast check or the video job ended (`finishedAt`) and whether it worked (`worked`). One document per job, replaced by each run. Written by each job when it ends; read by the API for the owner's Admin page (ADR-0258).
- `videoTranscripts/{videoId}`: a transcript of each Chris Tomer video. Written by the video job (ADR-0146).
- `geminiCalls/{YYYY-MM-DD}`: the day's Gemini requests. Written by the video job (ADR-0146).
- `videoSummaries/{videoId}-{place hash}`: what one video says for one county: a takeaway (`text`), up to 4 storms and four short lines, with a `format` number. Written once; one with another `format`, or none, is written again. Without a takeaway the other lines are shown alone. With no line at all, the video says nothing for the county, or the answers could not be used (`failures`; `failedBefore` counts such tries from before the stored answer). Written by the video job, and by the API when an area is opened (ADR-0189, ADR-0273, ADR-0298).
- `videoSummaryRuns/{videoId}`: the format number and a hash of the saved points the video was written for, so later runs look up no places. Written by the video job (ADR-0189).
- `videoSummaryCalls/{YYYY-MM-DD}`: the day's Claude requests for video summaries, at most 15, which `claudeCalls` counts too. Written by the video job (ADR-0189).
- `forecastRecords/{point}_{date}`: what each model forecast for one saved point (rounded to 0.01 degrees) on one date, as daily water and snow for up to 15 days, and wind, temperature, rain and freezing level for that date. Never expires. Written by the `forecastcheck` job from saved forecasts (ADR-0167, ADR-0247).
- `forecastRecords/benchmark_{site}_{date}`: what each model and ensemble forecast for one benchmark site on one date, for 0 to 14 days ahead. Never expires. Written by the `benchmark` command (ADR-0237).
- `benchmarkOpenMeteoCalls/{YYYY-MM-DD}`: the `benchmark` command's Open-Meteo calls for the day, at most 450. Written by that command (ADR-0237).
- `avalancheForecasts/{country}_{center}_{zone}_{valid day}_{issue time}`: one zone's avalanche forecast as issued, for every US and Canadian zone. Only created, never changed; a later issue is a new document. Never expires. Written by the digest job, read by `GET /history` and for the AI summary's last 7 days (ADR-0246, ADR-0290, ADR-0308).
- `avalancheZoneTiles/{country}_{south}_{west}_{date}`, such as `US_37_-108_2026-12-07`: the outlines of the avalanche zones inside one square degree on one morning, with each zone's center and ID, as JSON text. It tells which zone held a point that day, because Colorado and Avalanche Canada regroup their zones. Only created, never changed. Never expires. Written by the digest job, read by `GET /history` and for the AI summary's last 7 days (ADR-0290, ADR-0308).
- `avalancheBackfills/{country}`, such as `CA`: the next and the last past day to fill in `avalancheForecasts` for that country, back to 2026-10-01. Written and read by the digest job (ADR-0286).
- `avalancheReports/{source}_{source ID}`: one report of what someone saw outdoors, with the avalanches in it, in the same form for every source. Never the poster's name or user ID, or a photo. Replaced when the source changes it; hidden with `removedAt`, not deleted, when the source removes it. Never expires. Written by the API and the digest job, the only readers too (ADR-0287). CAIC's (`caic_…`) are written by the API alone, and only `GET /avalanche/activity` returns them, to the accounts `MEDI_CAIC_OWNEREMAIL` names (ADR-0318).
- `avalancheSources/{source}`: when a source was last collected or failed, how far back its history is read, any days it still has to catch up on, and the lease of a running collection. For CAIC also the page its backfill has reached, and `blockedAt` when CAIC refused Medi (ADR-0318). Written by the API and the digest job (ADR-0287).
- `forecastBackfill/{point}`: the past water forecasts for one rounded point; the document existing means the point is done. Written by the digest job (ADR-0182).
- `measuredWater/{triplet}_{date}`: the water one SNOTEL or British Columbia snow station gained in a day. Written by the digest job (ADR-0148, ADR-0178).
- `measuredWaterRuns/{date}`: the days already recorded in `measuredWater`. Written by the digest job (ADR-0148).
- `stationSnowWater/{network}_{stationId}_{date}`, such as `AB_05BB803_2026-12-30`: the water standing in the snow at one Alberta station on one day (`waterMm`), when the station read it (`readAt`, dated in Mountain Standard Time) and when Medi saved it (`recordedAt`). The only copy, because the province publishes 5 days; it never expires and `GET /snow/season` reads it. `measuredWater` holds gains instead. Written by the digest job (ADR-0204).
- `snowpackSummaries/{latitude}_{longitude}`, such as `37.8986_-107.7123` (4 decimals): the last snowpack summary worked out for a saved area's point, as JSON text (`summary`), and when its reading becomes more than 3 days old (`expiresAt`). It holds no user. A newer summary replaces it. Written and read by `GET /areas/{id}/glance` (ADR-0311).
- `waterFactors/{point}`: one saved point's water factor per weather model (measured over forecast water, 0.8 to 2.0), its station and period. A run replaces it, and removes it when the point no longer qualifies, but never because the scores list is empty; a point with no fresh scores keeps it at most 30 days. Written by `internal/waterfactor`, which no job calls yet (ADR-0208, ADR-0209).

**Firebase Auth** holds user accounts (its emulator today). The web server keeps no session itself: the browser holds the Firebase ID token (`medi_session`, at most an hour) and Firebase's refresh token (`medi_refresh`, 30 days after last use), both in HttpOnly cookies ([ADR-0223](adr/0223-session-renewal-with-a-refresh-cookie.md)).

**In-memory state in the API** (lost on restart):

- Location: elevation and place name per point, kept 30 days (a fallback elevation 1 hour, a failure 1 minute).
- Open-Meteo forecast and ensemble answers, kept an hour, with stale answers served up to 6 hours. The daily Open-Meteo call count is also kept in memory.
- Avalanche forecasts, NWS discussions, Environment Canada forecasts and CAIC's Regional Discussion.
- SNOTEL: the station list for 24 hours, one station's depth for an hour.
- Station history by day: each station's measured days for 30 days, and today's for 3 hours, at most 100 stations of 800 days ([ADR-0272](adr/0272-station-history-by-day.md)). `GET /history` uses it.
- The number of days `GET /history` and the AI summary have read today, for their shared daily cap (ADR-0290, ADR-0308).
- Per-user request counts for the rate limit. They are correct only with one API instance (ADR-0093).

**Browser:** the light/dark choice is kept in localStorage, and so is the last forecast opened (`medi.lastForecast`: latitude, longitude, saved area id and elevation), which `/forecast` with no point opens again.

**Terraform state** will live in the Cloud Storage bucket `<project-id>-tfstate` (ADR-0082).

Local email goes only to Mailpit, which keeps it on the developer's machine.
