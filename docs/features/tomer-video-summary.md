# What Chris Tomer says for an area

MEDI-408, [ADR-0189](../architecture/adr/0189-video-summaries-per-county.md). Security: [tomer-video-summary.md](../security/tomer-video-summary.md). The transcript it starts from: [video-forecast-transcript.md](video-forecast-transcript.md).

## Product

For a saved area, the forecast page has a third short block after the avalanche center's and the weather office's words: "What Chris Tomer says". It is a summary of at most 120 words of his newest "Mountain Weather Update" video: first the area's own part of its state, then the rest of the state, then the timing of the storms that reach it. It names him, gives the video's date and links to it on YouTube, and a line in Sources credits it. The daily email has the same block for each area.

The block is left out, and the rest of the page and email stay as they are, when:

- the video says nothing about the area's state or a region that holds it;
- the newest video is over 48 hours old;
- the point isn't a saved area, or its state can't be looked up;
- the day's Claude requests are used up, Claude fails, or no Claude key is set.

The video usually comes out in the morning, after the 5:30 AM email. So the email carries the day before's video, with its date.

## How it works

1. The hourly `videoforecast` job stores a new transcript, then reads the points of every saved area, looks up each point's county and state, and writes the summaries the newest video lacks, one per county, at most 10 a run. It does this also when the transcript step failed, for the last stored video. Once a run has written them all, later runs do nothing until there is a new video or the saved areas change.
2. `GET /areas/{id}/video-summary` returns `{ areaId, video: { title, url, publishedAt }, summary }`, or `video: null` when there is nothing to show. It writes the summary when the county has none yet, so an area saved later gets one when it is opened. After a failed request it waits 15 minutes before it asks again for that county.
3. The digest reads what is stored and never calls Claude.

The prompt asks for his words only: spoken amounts with their doubts and conditions kept, dates in place of "tomorrow", and nothing about other states. Code then checks the answer: plain text, no links, no number that isn't in the transcript, at most 120 words. An answer that fails is not shown; after two for one video, the county isn't asked again.

A video summary counts in the shared 40 Claude requests a day and in its own limit of 15.

## Settings

The API and the job use `MEDI_ANTHROPIC_APIKEY`, `MEDI_ANTHROPIC_MODEL` and `MEDI_ANTHROPIC_DAILYCAP`. Without the key the job stores the transcript, logs that summaries are off and exits 0.

The job exits 1 when a summary step fails and 0 when a limit stops it. Either way the transcript stays and the next run writes what is missing.

To write a video's summaries again, delete its `videoSummaries` documents in the Firestore console.
