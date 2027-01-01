# Admin status

MEDI-609, [ADR-0258](../architecture/adr/0258-each-daily-job-records-its-last-run.md); the candidate places are MEDI-848, [ADR-0941](../architecture/adr/0941-the-owner-sees-shared-custom-spots.md). Security: [admin-status.md](../security/admin-status.md).

## Product

The owner can also ask Claude for these jobs and caps, without the invite list or the candidate places ([Claude's area tools](claude-area-tools.md)).

The owner's Admin page (`/admin`, [who sees it](invites.md)) has a Status section under Invites. It says in words whether three of Medi's daily jobs work and how close Medi is to four of its daily caps, so the owner needn't wait for an alert email or open Google Cloud.

**Daily jobs:** the morning email, the forecast check ([forecast records](forecast-records.md)) and Chris Tomer's video. Each line is one of:

| The page says | It means                                                                                                                |
| ------------- | ----------------------------------------------------------------------------------------------------------------------- |
| Worked        | The last run ended with no failure. The time is when it finished, in Denver time                                        |
| Failed        | The last run ended with a failure. The logs say why ([runbook](../runbooks/alerts.md)); the page never shows error text |
| Late          | No run has finished in the last 26 hours. The line also says how the last one ended                                     |
| No record yet | The job has not finished since Medi began keeping this, which is not a failure                                          |
| Unknown       | This one line could not be read. The others stand                                                                       |

Only the last run counts, with no history. The morning email and the video job run several times each morning, so a later run that works replaces one that failed. A morning email run that only waits for an avalanche forecast worked. A video run that finds the day's Gemini requests used up shows as failed, because the newest video is still missing.

A run that can't start, because a setting is missing or wrong, or that is killed outright leaves no record. The page then keeps the run before it, and says the job is late after 26 hours. The alert email comes sooner.

**Under the video job's line** (MEDI-907): when the newest stored video came out, and how many counties have a summary of it, such as "Newest video: Thu, Dec 31, 10:06 AM MST. Areas in 4 counties have a summary of it." Areas in one county share [one summary](tomer-video-summary.md), so counties are what Medi can count. For each rule that refused Claude's answer, it says how many counties were refused by it. The rule is Medi's own fixed words. No summary, transcript, county or area shows.

**Not shown:** the daily recording of forecasts at the benchmark sites ([benchmark sites](benchmark-sites.md)) and its own cap of 450 Open-Meteo calls. MEDI-609 asked for the three jobs and four caps on this page only, so a quiet page says nothing about that recording.

**Used today:** the day's use against each cap, and when the day ends (midnight UTC, with the Denver time).

| Line                              | Counts                                                     | Cap                                                    |
| --------------------------------- | ---------------------------------------------------------- | ------------------------------------------------------ |
| Open-Meteo, for the site          | The API's [weighted calls](open-meteo-call-budget.md)      | `MEDI_OPENMETEO_DAILYCAP`, 8,000                       |
| Open-Meteo, for the morning email | The email job's weighted calls                             | 1,500, or `MEDI_OPENMETEO_DAILYCAP` when that is lower |
| Claude                            | Every [Claude request](claude-call-budget.md)              | `MEDI_ANTHROPIC_DAILYCAP`, 40                          |
| Welcome emails                    | Every press that tried to send one ([invites](invites.md)) | 20                                                     |

- A line says "Cap reached" when one more use no longer fits, and what stops until midnight UTC. An Open-Meteo forecast takes 8 calls, so its cap is reached a little under the number: at 7,993 of 8,000.
- Open-Meteo can also refuse calls itself before Medi's cap. That is not stored, so this page can't show it.
- Welcome emails share a second cap of 50 a day with the morning email ([daily digest](daily-digest.md)), which this page doesn't show.

**Candidates for official places:** [custom places](place-registry.md) that two or more users saved within 1 mile of each other, so the owner can learn of a spot worth adding to the [official list](official-places.md). Adding one is still a pull request on the list's file ([runbook](../runbooks/official-places.md#from-a-candidate)); the page has no button.

Each row has:

- the name most of those users gave it (a tie goes to the first in the alphabet). A name with 7 or more digits is not used, because it may be a point: Medi names an unnamed pin by its coordinates. With no other name, the row says "Unnamed spot";
- the middle of their areas, to 2 decimals, about half a mile;
- the median of their stored elevations, to the nearest 100 ft, left out when none is stored;
- how many users.

It has no user ID, email or saved point. At most 50 rows show, most users first. A group is the area with the most users within 1 mile of it, plus those areas, and each area counts in one row. So two areas of one row can be 2 miles apart, and a user left just outside a group isn't counted in it. Areas saved on an official place never count. A row stays after its spot is added to the official list, because the users' areas stay custom.

The section loads on its own, after the Invites section is on its way, so neither waits for the other. If all of it fails, it says "The status didn't load. Reload the page in a few minutes."

## API

`GET /admin/status`, for the owner only; anyone else gets 403 `not_owner`. It makes 7 plain Firestore reads, two queries for the newest video and its summaries, and one query of every saved area, in pages of 500, and nothing else: no data source, no Google Cloud API, and nothing taken from a cap. The query costs one document read per saved area, and stops with no list past 2,500 areas.

```json
{
  "jobs": [
    {
      "job": "morning_email",
      "state": "worked",
      "finishedAt": "2026-12-31T14:30:12Z",
      "late": false
    },
    { "job": "forecast_check", "state": "no_record", "late": false },
    { "job": "tomer_video", "state": "unknown", "late": false }
  ],
  "caps": [
    { "name": "open_meteo_site", "limit": 8000, "used": 1234, "reached": false },
    { "name": "open_meteo_email", "limit": 1500, "used": 310, "reached": false },
    { "name": "claude", "limit": 40, "used": 40, "reached": true },
    { "name": "welcome_emails", "limit": 20, "reached": false }
  ],
  "dayEndsAt": "2027-01-01T00:00:00Z",
  "candidates": [
    {
      "name": "Secret Bowl",
      "latitude": 37.91,
      "longitude": -107.71,
      "elevationFeet": 11200,
      "users": 3
    }
  ],
  "tomerVideo": {
    "publishedAt": "2026-12-31T17:06:00Z",
    "written": 4,
    "refused": [{ "rule": "takeaway: an amount that is not in the transcript", "counties": 1 }]
  }
}
```

`state` is `worked`, `failed`, `no_record` or `unknown`. `finishedAt` is there only for the first two. A cap with no `used` could not be read, as `welcome_emails` above. `candidates` is `[]` when no two users share a spot, and left out when the saved areas could not be read. `tomerVideo` is left out when it could not be read, and has no `publishedAt` when no video is stored.

## Architecture

- **Domain** (`apps/api/internal/adminstatus`): the lines, the 26 hours and the rule for a reached cap. `Service.Read` reads every job and cap line at the same time, within 5 seconds in all, and a failed read makes only its line unknown. `ReadForPage` also reads the candidate places and the newest video's summaries (`videosummary.ReadCoverage`) in the same 5 seconds; only the route uses it, so Claude's tool reads nothing from other users' areas. `RecordFinish` is what a job calls last: it gives the write 5 seconds of its own, also after a stopped run, and only logs a failure.
- **Adapter** (`apps/api/internal/adminstatus/firestorestatus`): `jobRuns/{job}` with `finishedAt` and `worked`, and reads of the count documents the caps keep.
- **Candidates** (`apps/api/internal/placecandidates`): the 1-mile grouping, the rounding and the 50 rows, behind the `Source` port that `firestoreareas.Store.CustomAreas` implements. An area saved before MEDI-842 and not read since is left out when the official list has its name within a mile, the same rule that decides it on read. Nothing is stored.
- **Jobs:** `cmd/digest`, `cmd/forecastcheck` and `cmd/videoforecast` each write their own record. A new daily job adds its name to `adminstatus.Jobs` and to `JOBS` in the web app.
- **Route** (`apps/api/cmd/api/adminstatus.go`): behind `requireOwner`. The caps come from the settings the API itself runs with; the email job's 1,500 is `openmeteo.DigestDailyCap`, which both use.
- **Web** (`apps/web/app/admin`): `status-section.tsx` in its own Suspense boundary, and `status.ts` with the port and every sentence. A line the API leaves out or sends in an odd shape reads as unknown.
- Tests: `adminstatus_test.go`, `placecandidates_test.go`, `firestoreareas_test.go` and `firestorestatus_test.go`, `apps/api/cmd/api/adminstatus_test.go`, each job's `main_test.go`, and `apps/web/app/admin/page.test.tsx`.
