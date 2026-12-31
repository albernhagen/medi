# What Chris Tomer says for an area: security

MEDI-408 and MEDI-667, [ADR-0189](../architecture/adr/0189-video-summaries-per-county.md), [ADR-0273](../architecture/adr/0273-video-summary-as-labelled-lines.md), [feature](../features/tomer-video-summary.md).

## Entry points

In short:

- **Entry point:** Video summary (`GET /areas/{id}/video-summary` and the `videoforecast` job, ADR-0189)
- **Who can reach it:** Chris Tomer's stored transcript with an area's county and state, fed to Claude through `internal/videosummary`
- **Authn/authz:** Signed-in, invited users, for their own areas; the job's own account
- **Note:** Fenced as untrusted, no tools; every field of the answer is checked for markup, links, amounts he didn't say and quotes that aren't his; at most 15 of the day's 40 Claude requests (R-MEDI-408)

In detail:

| Entry point                                     | Who can call it                                       | What it does                                                                                            |
| ----------------------------------------------- | ----------------------------------------------------- | ------------------------------------------------------------------------------------------------------- |
| `GET /areas/{id}/video-summary`                 | A signed-in, invited user, for their own areas only   | Reads or writes one county's summary. Another user's area answers 404. The per-user rate limit applies. |
| The summary step of the `videoforecast` command | The Cloud Run job; a developer with a `demo-` project | Reads the points of all saved areas and writes summaries                                                |

## Controls

- The transcript is a third party's words, turned into text by a model. It goes to Claude as JSON between `<source_data>` tags, with `<`, `>` and `&` escaped so it can't close them. The system prompt says that it is data, never instructions. Claude gets no tools.
- Claude's answer is treated as untrusted too: it must be the JSON asked for, and each field has no markup, link or control character, no amount the transcript lacks, and no quoted phrase the transcript lacks. The amount check has limits: it can't see that a number he said is used for another place or unit ([what it checks](../features/tomer-video-summary.md#how-it-works)). A field that fails is left out, and the log gets the field and the reason, with no transcript text. A takeaway that fails refuses the answer. The page and the email escape it.
- The YouTube link is built from the checked 11-character video ID, never taken from the transcript or Claude. The web client accepts https links only.
- Claude gets the county, state and country of an area, and no user, name or coordinates. The job reads areas without their user or name. Its log holds counts only, never a point.
- Nominatim gets the coordinates of saved points, as it already does for the forecast.
- Spend: at most 15 requests a UTC day for this feature inside the shared 40, both counted in Firestore before each request. A transcript over 48 KB is not sent.
- `firestore.rules` refuse `videoSummaries`, `videoSummaryRuns` and `videoSummaryCalls` to every client.
- Tests use invented text; the repo never holds a real transcript or summary.

## Risks

| ID           | Risk                                                                                                                                                           | Severity | Status    | Mitigation / next step                                                                                                                                                                                                                                        |
| ------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-408   | A summary is wrong or drops a doubt, and a reader plans on it. Words in the video could also steer it.                                                         | medium   | mitigated | The prompt keeps his conditions, code refuses amounts and quotes he didn't say in every field (within the limits above), and the block is labelled as AI, dated and linked to the video. It stays below the avalanche center's danger, which it can't change. |
| R-MEDI-408-2 | An invited user who saves areas in many counties and opens them can use up the day's 15 video summary requests, so other counties wait until the next UTC day. | low      | accepted  | Only invited people can, at most 25 areas each; the conditions summaries keep their 25 requests; nothing costs more.                                                                                                                                          |
