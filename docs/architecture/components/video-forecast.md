# Video forecast

Chris Tomer's forecast video, its transcript and the summary per county.

## Transcript

`apps/api/cmd/videoforecast` stores a transcript of Chris Tomer's newest "Mountain Weather Update" video, then writes a summary of it (a takeaway and a few labelled lines) for each county with a saved area.

The `internal/videoforecast` domain package finds the newest matching upload through its `Uploads` port (`internal/providers/youtube`, the YouTube Data API with an API key, never youtube.com), stops when `videoTranscripts/{videoId}` is already stored, counts one request in `geminiCalls/{YYYY-MM-DD}` (at most 3 a UTC day), and asks its `Transcriber` port (`internal/providers/gemini`, `generateContent` with the public video address) for the transcript. Only a finished, non-empty answer is stored, through `internal/videoforecast/firestorevideos`.

Like the digest, a `demo-` project uses the Firestore emulator and any other project Google's Firestore with the job's token; without `MEDI_GEMINI_APIKEY` it is off ([ADR-0146](../adr/0146-video-transcripts-from-gemini.md), [feature](../../features/video-forecast-transcript.md)).

## Summaries

`internal/videosummary` tells Claude which mountain region the county is in, from the checked-in table in `internal/region`, and asks for the county's summary through the same `Summarizer` port and daily cap as the area summary, and keeps it in `videoSummaries`. `shown.go` picks what to show: the newest text stored for the county or its region, with the video it is from ([ADR-0952](../adr/0952-always-show-the-newest-stored-video-summary.md)). The API serves that at `GET /areas/{id}/video-summary`, and asks Claude only when nothing is stored; the digest and Claude's tool only read. Each field of the answer is checked on its own, and a summary stored in an older format is written again. A takeaway that fails is asked for once more, then left out; "not covered" is doubted when the video has a summary for another county in the state. The answer follows a JSON schema, a cut-off answer keeps its complete fields, and the job asks again about a refused county every 3 hours until there is a newer video. Counties in one region share one request, and `budget.go` keeps enough of the day's requests for the new video ([ADR-0982](../adr/0982-keep-claude-requests-for-the-new-video.md), [ADR-0971](../adr/0971-video-summaries-as-structured-output-and-retries.md), [ADR-0189](../adr/0189-video-summaries-per-county.md), [ADR-0273](../adr/0273-video-summary-as-labelled-lines.md), [ADR-0298](../adr/0298-recover-from-a-refused-video-takeaway.md), [ADR-0321](../adr/0321-mountain-regions-and-the-rest-of-the-state.md), [feature](../../features/tomer-video-summary.md)).
