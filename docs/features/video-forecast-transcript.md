# Chris Tomer video transcript

MEDI-420, [ADR-0146](../architecture/adr/0146-video-transcripts-from-gemini.md). Security: [video-forecast-transcript.md](../security/video-forecast-transcript.md).

## Product

Chris Tomer posts a "Mountain Weather Update" video on the YouTube channel @TheChristomer most days. This is the data half of showing that forecast in Medi: a command stores a transcript of the newest video, plus the numbers its on-screen maps show. Users see nothing yet. MEDI-408 will show summaries of it.

## How it works

`apps/api/cmd/videoforecast -project <id>` runs once, and a schedule may run it many times a day:

1. It reads the channel's 50 newest uploads with the YouTube Data API (`internal/providers/youtube`): channels, playlistItems and videos, 3 quota units a run. It keeps public, processed videos that are not upcoming or live, and picks the most recently published one whose title holds "Mountain Weather Update", in any case. It never fetches pages, captions, audio or video from youtube.com.
2. When `videoTranscripts/{videoId}` already exists in Firestore, it stops. No Gemini request is made.
3. It counts one request in `geminiCalls/{YYYY-MM-DD}` (UTC) in a Firestore transaction. Once 3 are counted that day, it stops: that caps every video together, so a failing video is tried at most 3 times a day.
4. It sends one `generateContent` request to Gemini (`internal/providers/gemini`) with the video's public YouTube address as `fileData`, low media resolution, low thinking, at most 32,768 output tokens and a 5-minute timeout. Gemini reads the video itself. The answer is JSON: the timed transcript and a list of on-screen numbers, each a label and a value.
5. Only an answer that finished (`STOP`) with a non-empty transcript of at most 512 KB is stored, with the video ID, title, publish time, model and time stored. At most 200 numbers are kept. A cut-off, blocked, empty or malformed answer stores nothing.

On any error (YouTube, Gemini including HTTP 402 for an empty prepaid balance, or Firestore), nothing is stored or deleted, so the last stored transcript stays. The log has the HTTP status and never the key.

A run that finds the day's 3 requests used up logs a warning, because the newest video is still not stored and earlier runs that day must have failed.

A stored transcript is never refreshed, even if the channel changes the video under the same ID. To store it again, delete `videoTranscripts/{videoId}` in the Firestore console; the next run asks Gemini again if the day's requests allow it.

The domain rules are in `internal/videoforecast`; Firestore is `internal/videoforecast/firestorevideos`.

## Settings

| Variable              | Needed                    | Meaning                                                                                    |
| --------------------- | ------------------------- | ------------------------------------------------------------------------------------------ |
| `MEDI_GEMINI_APIKEY`  | no                        | Unset: the command logs that the feature is off and exits 0 without any request.           |
| `MEDI_GEMINI_MODEL`   | no                        | Default `gemini-3.8-flash`. `gemini-3.5-flash-lite` is cheaper but missed the map numbers. |
| `MEDI_YOUTUBE_APIKEY` | with `MEDI_GEMINI_APIKEY` | A Google Cloud API key allowed only the YouTube Data API v3.                               |
| `MEDI_APP_USERAGENT`  | yes                       | User-Agent for both calls.                                                                 |

A `demo-` project needs `FIRESTORE_EMULATOR_HOST` (and `MEDI_APP_ENVIRONMENT=local`). Any other project uses Google's Firestore with the service account's token from the metadata server, as a Cloud Run job.

Exit codes: 0 for stored, already stored, no matching video, the day's limit reached, or off; 1 when a step failed; 2 for a bad setting.

## Why a separate YouTube key

The Gemini key answers 401 on the YouTube Data API. The Cloud Run service account's metadata token carries the `cloud-platform` scope, and the YouTube Data API wants a YouTube scope for OAuth calls, so the command reads public data with an API key instead, sent in the `X-Goog-Api-Key` header. The infra ticket creates that key, restricted to the YouTube Data API, as a secret.

## What a live test showed

On 2026-12-30 this exact request (schema, JSON answer, low thinking) ran once against the live Gemini API on a 27-minute video: 60 seconds, 137,398 tokens in, 10,564 out, finish reason `STOP`, a full transcript and 130 on-screen numbers.

**The on-screen numbers are not reliable.** An earlier request for the same video, with another prompt, read several map totals differently: one resort was 15 inches in one answer and 24 in the other. Don't show these numbers to users. The spoken forecast matched in the passages compared.

## Cost

A 27-minute video was about 137,000 tokens in and 16,000 out (thinking included) on `gemini-3.8-flash`, in 105 seconds. One video a day is one request; failures add at most 2 more that day.
