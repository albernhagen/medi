# What Chris Tomer says for an area

MEDI-408, MEDI-667, MEDI-772 and MEDI-775, [ADR-0189](../architecture/adr/0189-video-summaries-per-county.md), [ADR-0273](../architecture/adr/0273-video-summary-as-labelled-lines.md), [ADR-0298](../architecture/adr/0298-recover-from-a-refused-video-takeaway.md) and [ADR-0321](../architecture/adr/0321-mountain-regions-and-the-rest-of-the-state.md). Security: [tomer-video-summary.md](../security/tomer-video-summary.md). The transcript it starts from: [video-forecast-transcript.md](video-forecast-transcript.md).

## Product

For a saved area, the forecast page has a Tomer tab ([area views](area-views.md), MEDI-757) with one short block: "What Chris Tomer says". Without a summary there is no tab. Every view of a saved area asks for the summary, to know that. It says what his newest "Mountain Weather Update" video means for the area, so a reader can tell in ten seconds what he expects there, when, how sure he is and what it depends on. It opens with one takeaway, then has a labelled line for each thing he talks about, in this order. A line he gives nothing for is left out. The takeaway is left out too when Medi could not check it but another line passed, and when he speaks only of the rest of the state.

| Label                                   | What it holds                                                                                                                                    | At most        |
| --------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------ | -------------- |
| (none, it is first)                     | The takeaway: the next storm that matters, its dates and how sure he is. Or that no real storm is in sight, through a date.                      | 30 words       |
| Storms                                  | One entry a storm, in date order, only for the area's mountains, the whole state or a wider region that holds them. Dates he only lists go last. | 4, of 20 words |
| How much                                | The amounts he says out loud, each with its place and period. It may open by saying he gave none for the area's own mountains.                   | 35 words       |
| Rest of Colorado (the area's own state) | What he says for the state's other mountains: which he favors, amounts with their place and period, and which miss out.                          | 50 words       |
| How sure he is                          | How sure he is, and what has to happen first.                                                                                                    | 35 words       |
| What changed                            | What he says moved since his last video. Medi doesn't compare videos itself.                                                                     | 25 words       |
| Wind and temperature                    | For the area's mountains or the whole state, with the place he names.                                                                            | 30 words       |

The area's mountains are the [mountain region](mountain-regions.md) its county is in, such as the San Juans in southwest Colorado for Red Mountain Pass. What he says for the region's names and places, or for a wider region that holds it ("the southern mountains", "statewide"), counts for the area. What he says for another region of the state goes only under "Rest of Colorado". For a county with no region in Medi's table, Claude is asked for no such line: what he says for the state counts for the area. If it gives one anyway, the line is left out.

The block names him, gives the day and time the video came out and links to it on YouTube, and a line in Sources credits it. The daily email has the same block, with the same labels in the same order, for each area. When two areas in one email share a state, the "Rest of" line shows once, in the first block that has one.

The block is left out, with its tab on the page, and the rest of the page and email stay as they are, when:

- the video says nothing about the area's state or a region that holds it;
- the newest video is over 48 hours old;
- the point isn't a saved area, or its state can't be looked up;
- the day's Claude requests are used up, Claude fails, or no Claude key is set;
- no line of Claude's answers passed the checks, in two tries.

The page and the email never say that he said nothing about an area: they can't tell these reasons apart.

The video usually comes out in the morning, after the 5:30 AM email. So the email carries the day before's video, with its date.

## How it works

1. The hourly `videoforecast` job stores a new transcript, then reads the points of every saved area, looks up each point's county and state, and writes the summaries the newest video lacks, one per county, at most 10 a run. It does this also when the transcript step failed, for the last stored video. Once a run has written them all, later runs do nothing until there is a new video or the saved areas change.
2. `GET /areas/{id}/video-summary` returns `{ areaId, video: { title, url, publishedAt }, summary, storms: [{ when, what }], amounts, dependsOn, changed, windAndTemperature, restOfState, state }`, or `video: null` when there is nothing to show. `summary` is the takeaway, and an empty line is left out. `state` is the name for the "Rest of" label and comes only with `restOfState`. The page shows `summary` alone when an older API sends nothing else, and no "Rest of" line when it doesn't send that one. It writes the summary when the county has none yet, so an area saved later gets one when it is opened. After a failed request it waits 15 minutes before it asks again for that county.
3. The digest reads the stored video summary and never asks Claude for one.

The request gives Claude the area's region, its corner of the state, its other names and its places, and the same for the state's other regions. The prompt also says that one name can stand for two places: "Red Mountain" beside Revelstoke, Schweitzer or Whitewater is the ski area in British Columbia, not Red Mountain Pass.

The prompt asks for his words only: spoken amounts with their place, doubts and conditions kept, nothing about other states, and nothing about what a storm means for the area that he doesn't say. It also asks for no filler (MEDI-773):

- a takeaway that changes which days to ski;
- the region's name or the one he used, never the county, which he doesn't say;
- an empty field, not a line saying something is missing;
- one Storms entry for one system, and dates he only lists together, as "Also listed: Jan 4, Jan 6 to 9";
- no doubt about another state's mountains given as doubt about this area;
- an in-joke said by what it means, or left out;
- dates in place of "tomorrow", "this afternoon" or "the next few days";
- no storm that is over when the reader sees it, unless it was the main event.

The prompt holds two worked examples with made-up transcripts, one with a storm coming and an amount for another region, and one with no storm.

Code then checks every field: plain text, no links, no amount that isn't in the transcript, and no quoted phrase that isn't in it. The amounts it checks are:

- every number in digits, except dates, and every number from ten up in words;
- a smaller number in words with a unit at most three words after it, such as "five more inches". The units are inches, feet, miles, degrees, percent, mph and the metric ones;
- an amount with no number, such as "a foot", "several feet", "a few inches", "double digits" or "teens". He must have said the same one: "half a foot", "3/4 of a foot" and "a foot and a half of snow" don't allow "a foot". "A high degree of confidence" is not an amount, nor is "a degree of certainty" or "of uncertainty", even with a temperature word right after. A part with a count, such as "a half" or "three quarters", still counts with words such as "more" or "fresh" before the unit, as in "two and a half more feet". "A third storm brings inches" is not an amount.

It doesn't check these, so only the prompt guards them: a number he did say but for another place, period or unit, such as the "two" of "two and a half feet"; a number below ten in words with no unit near it; "a half" or another part with a word before the unit that is not on the check's short list (`describing` in `writer.go`), such as "a half or more feet"; words with no amount, such as "feet of snow"; and doubts left out, such as "less than".

The transcript's timestamps don't count as spoken numbers. A field over its limit loses whole sentences from its end, so the prompt asks for a few words fewer than the limit.

A What changed, Wind and temperature or Rest of the state line that only says something is missing, such as "No wind given", is left out too. Code knows the usual wordings; a line with anything else in it is kept. Only the prompt guards other fields and other wordings. An answer that names the county is shown as it is.

A Rest of the state line whose words are all in one of the area's lines is left out. Only the prompt guards the same fact in other words, and words put under the wrong region.

A line that fails is left out. One bad storm drops the whole Storms line, because a list with a storm missing would look complete.

Two steps keep one bad sentence from costing a county its block:

- **A takeaway that fails is asked for once more, in the same run.** The second request adds one sentence of Medi's own to the instructions, with the rule that was broken, such as "an amount that is not in the transcript". It never holds the refused words. If that takeaway fails too, or the request does, the lines that passed are stored without a takeaway: the second answer's, or else the first's. An answer with only a Rest of the state line needs no takeaway; when that line fails its check, or the county has no region in Medi's table, it is asked for once more in the same way.
- **"Not covered" is doubted when the same video has a summary for another county in the state.** That answer counts as a failed try, also when the other county got its summary later in the same run, and the next run asks again.

A county with nothing to show after two tries isn't asked again for that video. So one county costs at most 4 of the day's 15 requests, besides the Claude client's own retry when a request fails.

A full answer is about 600 tokens, well under the 3,072 a Claude request may write.

## Changing the fields

Each stored summary has a format number (`CurrentFormat` in `apps/api/internal/videosummary/videosummary.go`, now 4). A summary with another number, or none, counts as not written: the page and the email show nothing for it, and the next job run or page view writes it again, once, inside the daily limits. Raise the number when the fields, their meaning or what the prompt asks for change. The mark that a video is covered holds the number too, so it can't hide old summaries.

A video summary counts in the shared 40 Claude requests a day and in its own limit of 15.

## Why a county has no block

The job logs one line, "video summary: a county is done", for each county it gets to, with `video`, `county`, `state`, `outcome` and, in `failed`, each rule an answer broke. It holds no transcript or summary text and no saved point. The API logs the same line when an opened page writes a summary.

| `outcome`                                                       | Meaning                                                                                                         |
| --------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------- |
| `written`                                                       | Stored whole. A rule after "first answer:" was broken only by the answer that was asked again.                  |
| `written, fields dropped`                                       | Stored without the fields in `failed`; without a takeaway when that is one of them.                             |
| `refused`                                                       | Nothing could be used, or "not covered" was doubted. The next run asks again, up to two tries.                  |
| `not covered`                                                   | Claude says the video doesn't cover the area's state or region, and no other county in the state has a summary. |
| `written before`, `not covered before` and `given up on before` | Nothing was asked: this is what an earlier run or an opened page stored.                                        |

A county with no line was not reached. Its point could not be looked up, or its lookup named no state: the log gives the number of those and the reason, and the next run looks them up again. Or the run stopped first, which the last line of the run says. When the video and the saved areas haven't changed since every county was done, the run ends with `unchanged=true` and no county lines: look at the earlier runs.

## Settings

The API and the job use `MEDI_ANTHROPIC_APIKEY`, `MEDI_ANTHROPIC_MODEL` and `MEDI_ANTHROPIC_DAILYCAP`. Without the key the job stores the transcript, logs that summaries are off and exits 0.

The job exits 1 when a summary step fails and 0 when a limit stops it. Either way the transcript stays and the next run writes what is missing.

To write a video's summaries again, delete its `videoSummaries` documents in the Firestore console.
