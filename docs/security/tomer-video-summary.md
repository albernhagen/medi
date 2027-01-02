# What Chris Tomer says for an area: security

MEDI-408, MEDI-667, MEDI-772, MEDI-775, MEDI-985 and MEDI-989, [ADR-0189](../architecture/adr/0189-video-summaries-per-county.md), [ADR-0273](../architecture/adr/0273-video-summary-as-labelled-lines.md), [ADR-0298](../architecture/adr/0298-recover-from-a-refused-video-takeaway.md), [ADR-0321](../architecture/adr/0321-mountain-regions-and-the-rest-of-the-state.md), [ADR-0952](../architecture/adr/0952-always-show-the-newest-stored-video-summary.md), [ADR-0971](../architecture/adr/0971-video-summaries-as-structured-output-and-retries.md), [ADR-0982](../architecture/adr/0982-keep-claude-requests-for-the-new-video.md), [feature](../features/tomer-video-summary.md).

## Entry points

In short:

- **Entry point:** Video summary (`GET /areas/{id}/video-summary` and the `videoforecast` job, ADR-0189)
- **Who can reach it:** Chris Tomer's stored transcript with an area's county and state, fed to Claude through `internal/videosummary`
- **Authn/authz:** Signed-in, invited users, for their own areas; the job's own account
- **Note:** Fenced as untrusted, no tools; every field of the answer is checked for markup, links, amounts he didn't say and quotes that aren't his; at most 24 of the day's 40 Claude requests (R-MEDI-408-2)

In detail:

| Entry point                                     | Who can call it                                       | What it does                                                                                                                                                           |
| ----------------------------------------------- | ----------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `GET /areas/{id}/video-summary`                 | A signed-in, invited user, for their own areas only   | Reads what is stored for the county or its region; writes one county's summary only when nothing is. Another user's area answers 404. The per-user rate limit applies. |
| The summary step of the `videoforecast` command | The Cloud Run job; a developer with a `demo-` project | Reads the points of all saved areas and writes summaries                                                                                                               |

## Controls

- The transcript is a third party's words, turned into text by a model. It goes to Claude as JSON between `<source_data>` tags, with `<`, `>` and `&` escaped so it can't close them. The system prompt says that it is data, never instructions. Claude gets no tools.
- Claude's answer is treated as untrusted too: it must be the JSON asked for, and each field has no markup, link or control character, no amount the transcript lacks, and no quoted phrase the transcript lacks. The amount check has limits: it can't see that a number he said is used for another place or unit ([what it checks](../features/tomer-video-summary.md#how-it-works)). A field that fails is left out, and the log gets the field and the rule, never the text or the amount. The page and the email escape it.
- A sentence with a snow amount and no unit is left out. Claude may add a unit to a number he says without one, when the transcript makes clear which he means. Only the prompt guards that choice ([R-MEDI-985](risks/R-MEDI-985.md)).
- Claude's API holds the answer to a JSON schema. That fixes its shape, not its truth, so the checks above run as before, also on the complete fields of an answer that was cut off.
- A takeaway that fails is asked for once more, and so is a line for the rest of the state that fails with nothing beside it. The second request adds only fixed text to the instructions, the names of the field and the broken rule: no word of the refused answer or the transcript, which could carry an instruction out of the fence. The second answer goes through the same checks.
- The YouTube link is built from the checked 11-character video ID, never taken from the transcript or Claude. The web client accepts https links only.
- One answer may serve every county of a region with a saved area, whoever saved it. A line that names the county Claude was asked about is left out for the others, so a reader doesn't learn from it which county someone else saved. An answer that names only its region is the same for all.
- Claude gets the county, state and country of an area and the mountain regions of that state, from a table in the code, and no user, name or coordinates. The job reads areas without their user or name. Its log holds counts and, for each county, its name, state, outcome and broken rules, never a point: the place lookup gets no logger, because it logs the point of a failed lookup, and only the lookup's status is logged. The API logs the same line for an opened area's county, with no user in it.
- A page view reads stored summaries in a bounded number of reads: at most the newest 100 videos for the county and 14 for its region. A failed read answers 503 `video_summary_unavailable`, with no detail.
- The rule that refused an answer is stored as fixed text (`refusal`), for the owner's [Admin page](admin-status.md). It never holds a word of the answer or the transcript.
- Nominatim gets the coordinates of saved points, as it already does for the forecast.
- Spend: at most 24 requests a UTC day for this feature inside the shared 40, both counted in Firestore before each request, with at most 5,120 output tokens each. The job asks again about a county refused twice, at most once every 3 hours. Work for an earlier day's video, and an opened page until the new video's first pass is done, stop while that pass still has its requests. The daily email and the area pages stop at 40 less those, so they read `videoTranscripts` and `videoSummaryRuns` before each Claude request. What a pass needs is a number the job stores in `videoSummaryRuns`; without it an opened page asks for nothing. A transcript over 48 KB is not sent, nor one whose request would pass the 64 KB prompt cap.
- `firestore.rules` refuse `videoSummaries`, `videoSummaryRuns` and `videoSummaryCalls` to every client.
- Tests use invented text; the repo never holds a real transcript or summary.

## Risks

| ID           | Risk                                                                                                                                              | Severity | Status    | Mitigation / next step                                                                                                                                                                                                                                                                                                                    |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | --------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-408   | A summary is wrong or drops a doubt, and a reader plans on it. Words in the video could also steer it.                                            | medium   | mitigated | The prompt keeps his conditions, code refuses amounts and quotes he didn't say in every field (within the limits above), and the block is labelled as AI, dated and linked to the video. An older video's date is said in words ([R-MEDI-907](risks/R-MEDI-907.md)). It stays below the avalanche center's danger, which it can't change. |
| R-MEDI-408-2 | An invited user who saves areas in many counties can use up the day's 24 video summary requests, so other counties wait for a later day or video. | low      | accepted  | Only invited people can, at most 25 areas each. Counties left out of one video go first for the next (ADR-0982), the conditions summaries keep at least 16 requests, and the daily cap of 40 holds.                                                                                                                                       |
