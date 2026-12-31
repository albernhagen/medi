# What Chris Tomer says for an area

MEDI-408 and MEDI-667, [ADR-0189](../architecture/adr/0189-video-summaries-per-county.md) and [ADR-0273](../architecture/adr/0273-video-summary-as-labelled-lines.md). Security: [tomer-video-summary.md](../security/tomer-video-summary.md). The transcript it starts from: [video-forecast-transcript.md](video-forecast-transcript.md).

## Product

For a saved area, the forecast page has a third short block after the avalanche center's and the weather office's words: "What Chris Tomer says". It says what his newest "Mountain Weather Update" video means for the area, so a reader can tell in ten seconds what he expects there, when, how sure he is and what it depends on. It opens with one takeaway, then has a labelled line for each thing he talks about, in this order. A line he gives nothing for is left out.

| Label                | What it holds                                                                                                                  | At most        |
| -------------------- | ------------------------------------------------------------------------------------------------------------------------------ | -------------- |
| (none, it is first)  | The takeaway: the next storm that matters, its dates and how sure he is. Or that no real storm is in sight, through a date.    | 30 words       |
| Storms               | One entry a storm, in date order, only for the area, its state or a region that holds it. Dates he only lists go last.         | 4, of 20 words |
| How much             | The amounts he says out loud, each with its place and period. It may open by saying he gave none for the area's own mountains. | 35 words       |
| How sure he is       | How sure he is, and what has to happen first.                                                                                  | 35 words       |
| What changed         | What he says moved since his last video. Medi doesn't compare videos itself.                                                   | 25 words       |
| Wind and temperature | For the area or its state, with the place he names.                                                                            | 30 words       |

The block names him, gives the video's date and links to it on YouTube, and a line in Sources credits it. The daily email has the same block, with the same labels in the same order, for each area.

The block is left out, and the rest of the page and email stay as they are, when:

- the video says nothing about the area's state or a region that holds it;
- the newest video is over 48 hours old;
- the point isn't a saved area, or its state can't be looked up;
- the day's Claude requests are used up, Claude fails, or no Claude key is set.

The video usually comes out in the morning, after the 5:30 AM email. So the email carries the day before's video, with its date.

## How it works

1. The hourly `videoforecast` job stores a new transcript, then reads the points of every saved area, looks up each point's county and state, and writes the summaries the newest video lacks, one per county, at most 10 a run. It does this also when the transcript step failed, for the last stored video. Once a run has written them all, later runs do nothing until there is a new video or the saved areas change.
2. `GET /areas/{id}/video-summary` returns `{ areaId, video: { title, url, publishedAt }, summary, storms: [{ when, what }], amounts, dependsOn, changed, windAndTemperature }`, or `video: null` when there is nothing to show. `summary` is the takeaway, and an empty line is left out. The page shows `summary` alone when an older API sends nothing else. It writes the summary when the county has none yet, so an area saved later gets one when it is opened. After a failed request it waits 15 minutes before it asks again for that county.
3. The digest reads what is stored and never calls Claude.

The prompt asks for his words only: spoken amounts with their place, doubts and conditions kept, nothing about other states, and nothing about what a storm means for the area that he doesn't say. It also asks for no filler (MEDI-773):

- a takeaway that changes which days to ski;
- the mountain range or corner of the state, never the county, which he doesn't say;
- an empty field, not a line saying something is missing;
- one Storms entry for one system, and dates he only lists together, as "Also listed: Jan 4, Jan 6 to 9";
- no doubt about another state's mountains given as doubt about this area;
- an in-joke said by what it means, or left out;
- dates in place of "tomorrow", "this afternoon" or "the next few days";
- no storm that is over when the reader sees it, unless it was the main event.

The prompt holds two worked examples with made-up transcripts, one with a storm coming and one with none.

Code then checks every field: plain text, no links, no amount that isn't in the transcript, and no quoted phrase that isn't in it. The amounts it checks are:

- every number in digits, except dates, and every number from ten up in words;
- a smaller number in words with a unit at most three words after it, such as "five more inches". The units are inches, feet, miles, degrees, percent, mph and the metric ones;
- an amount with no number, such as "a foot", "several feet", "a few inches", "double digits" or "teens". He must have said the same one: "half a foot", "3/4 of a foot" and "a foot and a half of snow" don't allow "a foot". "A high degree of confidence" is not an amount, nor is "a degree of certainty" or "of uncertainty", even with a temperature word right after. A part with a count, such as "a half" or "three quarters", still counts with words such as "more" or "fresh" before the unit, as in "two and a half more feet". "A third storm brings inches" is not an amount.

It doesn't check these, so only the prompt guards them: a number he did say but for another place, period or unit, such as the "two" of "two and a half feet"; a number below ten in words with no unit near it; "a half" or another part with a word before the unit that is not on the check's short list (`describing` in `writer.go`), such as "a half or more feet"; words with no amount, such as "feet of snow"; and doubts left out, such as "less than".

The transcript's timestamps don't count as spoken numbers. A field over its limit loses whole sentences from its end, so the prompt asks for a few words fewer than the limit.

A What changed or Wind and temperature line that only says something is missing, such as "No wind given", is left out too. Code knows the usual wordings; a line with anything else in it is kept. Only the prompt guards other fields and other wordings. An answer that names the county is shown as it is.

- A line that fails is left out, and the log says which one and why, with no transcript text. One bad storm drops the whole Storms line, because a list with a storm missing would look complete.
- A takeaway that fails means nothing is stored. After two such answers for one video, the county isn't asked again.

A full answer is about 500 tokens, well under the 3,072 a Claude request may write.

## Changing the fields

Each stored summary has a format number (`CurrentFormat` in `apps/api/internal/videosummary/videosummary.go`, now 3). A summary with another number, or none, counts as not written: the page and the email show nothing for it, and the next job run or page view writes it again, once, inside the daily limits. Raise the number when the fields, their meaning or what the prompt asks for change. The mark that a video is covered holds the number too, so it can't hide old summaries.

A video summary counts in the shared 40 Claude requests a day and in its own limit of 15.

## Settings

The API and the job use `MEDI_ANTHROPIC_APIKEY`, `MEDI_ANTHROPIC_MODEL` and `MEDI_ANTHROPIC_DAILYCAP`. Without the key the job stores the transcript, logs that summaries are off and exits 0.

The job exits 1 when a summary step fails and 0 when a limit stops it. Either way the transcript stays and the next run writes what is missing.

To write a video's summaries again, delete its `videoSummaries` documents in the Firestore console.
