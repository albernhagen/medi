# Chris Tomer video transcript: security

MEDI-420, [ADR-0146](../architecture/adr/0146-video-transcripts-from-gemini.md), [feature](../features/video-forecast-transcript.md).

## Entry point and boundaries

In short:

- **Entry point:** `videoforecast` command (`cmd/videoforecast`, ADR-0146)
- **Who can reach it:** A developer on their own machine (`demo-` project); in prod, a Cloud Run job started by Cloud Scheduler
- **Authn/authz:** `demo-` project: the Firestore emulator. Real project: the job's metadata server token for Firestore; Gemini and YouTube keys from the environment, sent in headers; no inbound port
- **Note:** Finds Chris Tomer's newest video with the YouTube Data API only, never youtube.com; Gemini reads the public video; at most 3 Gemini requests a UTC day, counted in Firestore; stored transcripts are a third party's words, untrusted (R-MEDI-420, R-MEDI-420-2)

In detail:

| Entry point                              | Who can run it                                                                                          | Credentials                                                                                                  |
| ---------------------------------------- | ------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------ |
| `videoforecast` command (`apps/api/cmd`) | A developer on their own machine (`demo-` project); in prod, a Cloud Run job started by Cloud Scheduler | `MEDI_GEMINI_APIKEY`, `MEDI_YOUTUBE_APIKEY` from the environment; Firestore: the job's metadata server token |

It has no inbound port. It calls three services, each over HTTPS: `www.googleapis.com/youtube/v3` (YouTube Data API), `generativelanguage.googleapis.com` (Gemini) and Firestore. It never calls youtube.com; Gemini reads the public video itself.

## Controls

- Both keys go in request headers (`X-Goog-Api-Key`, `x-goog-api-key`), never in a URL, so a logged URL error can't hold them. Errors and logs carry the HTTP status and fixed text, never the key or the provider's error text. Tests check this.
- Spend cap: at most 3 Gemini requests a UTC day, counted in Firestore before each request; no request when the count can't be read. Each request caps output at 32,768 tokens and times out after 5 minutes. The YouTube side costs 3 quota units a run.
- When the newest video is stored, the run stops before Gemini, so a frequent schedule costs nothing more.
- The video ID must be 11 YouTube ID characters before it becomes a watch address or a Firestore document ID. The model name must be a plain model ID before it becomes part of the request path.
- Answers are capped (YouTube 1 MB, Gemini 2 MB), and only a finished JSON answer is stored: transcript at most 512 KB, title cut to 300 bytes.
- `firestore.rules` refuse `videoTranscripts` and `geminiCalls` to every client.
- Fixtures are invented text; the repo never holds a real transcript.

## Risks

| ID           | Risk                                                                                                                                                                                  | Severity | Status    | Mitigation / next step                                                                                                                                                     |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | --------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-420   | The stored transcript is a third party's words, produced by a model from a video Medi doesn't control. Spoken or on-screen text could carry instructions aimed at a later summarizer. | medium   | mitigated | Stored as data only. The summarizer fences it as untrusted text and checks the answer ([tomer-video-summary.md](tomer-video-summary.md)).                                  |
| R-MEDI-420-2 | A leaked `MEDI_GEMINI_APIKEY` or `MEDI_YOUTUBE_APIKEY` lets anyone spend on the prepaid Gemini balance or the YouTube quota.                                                          | medium   | open      | Keep both in Secret Manager, readable only by the job's service account (infra ticket); restrict the YouTube key to the YouTube Data API; a prepaid balance caps the loss. |
