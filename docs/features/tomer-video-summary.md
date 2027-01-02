# What Chris Tomer says for an area

MEDI-408, MEDI-667, MEDI-772, MEDI-775, MEDI-907, MEDI-980, MEDI-985 and MEDI-989, [ADR-0189](../architecture/adr/0189-video-summaries-per-county.md), [ADR-0273](../architecture/adr/0273-video-summary-as-labelled-lines.md), [ADR-0298](../architecture/adr/0298-recover-from-a-refused-video-takeaway.md), [ADR-0321](../architecture/adr/0321-mountain-regions-and-the-rest-of-the-state.md), [ADR-0952](../architecture/adr/0952-always-show-the-newest-stored-video-summary.md), [ADR-0971](../architecture/adr/0971-video-summaries-as-structured-output-and-retries.md), [ADR-0975](../architecture/adr/0975-video-summary-snow-units-and-borrowing-across-formats.md) and [ADR-0982](../architecture/adr/0982-keep-claude-requests-for-the-new-video.md). Security: [tomer-video-summary.md](../security/tomer-video-summary.md). The transcript it starts from: [video-forecast-transcript.md](video-forecast-transcript.md).

## Product

Every saved area's forecast page has a Tomer tab ([area views](area-views.md), MEDI-757) with one short block: "What Chris Tomer says". It says what his "Mountain Weather Update" video means for the area, so a reader can tell in ten seconds what he expects there, when, how sure he is and what it depends on. It opens with one takeaway, then has a labelled line for each thing he talks about, in this order. A line he gives nothing for is left out, and so is a line that only says so. A snow amount is shown with its unit. The takeaway is left out too when Medi could not check it but another line passed, and when he speaks only of the rest of the state.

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

The block names him, gives the day and time the video came out and links to it on YouTube, and a line in Sources credits it. The daily email has the same block, with the same labels in the same order, for each area. When two areas in one email share a state, the "Rest of" line shows once: from the newest video among their blocks, and in the first of those.

### Which summary shows

The newest one Medi has, until a newer one replaces it (MEDI-907). The first of these that is stored:

1. the county's summary of the newest video;
2. another county's summary of that video, when that county is in the same [mountain region](mountain-regions.md);
3. the county's newest earlier summary;
4. the region's newest earlier summary.

The county's own summary counts also when it is in an earlier format. One from another county counts from format 4 on, the first that was written for the whole region, and without the lines that name that county. This goes by the format of the text, also when it is the text a rewrite was to replace. One in the current format comes before an older one, so changing the rules blanks nothing while the job writes the summaries again. Medi looks for the county in the newest 100 videos and for the region in the newest 14.

The video's date always shows. When the video is older than yesterday's, in the area's time zone, the block opens with "From his video of Mon, Dec 28. Medi has no newer summary for this area yet." When there is a newer video without a summary for the area, a link names it: "Watch his newest video, Thu, Dec 31". Dates in an old summary can be in the past; they stay as written.

Counties in one region share one answer of Claude's (MEDI-989), so their blocks read the same. Only a line that names one of the counties is left out for the others.

With nothing stored, the tab says "No summary for this area yet." and links to the newest video. When the call fails, it says that the summary couldn't be loaded. When Claude's answers for a county can't be used, the job keeps trying, every 3 hours or so, until there is a newer video. The page and the email never say that he said nothing about an area: Medi can't tell that from a refused answer, a used-up limit or a summary that isn't written yet.

The email leaves the block out when nothing is stored, and when the video is over 7 days old. The page has no age limit. A point that isn't saved has no tab.

The video usually comes out in the morning, after the 5:30 AM email. So the email carries the day before's video, with its date.

The owner's [Admin page](admin-status.md) says when the newest video came out, in how many counties areas have a summary of it, and which rule refused the others.

## How it works

1. The hourly `videoforecast` job stores a new transcript, then reads the points of every saved area, looks up each point's county and state, and writes the summaries the newest video lacks. It makes one request for all the counties of a mountain region, and one for each county with no region in Medi's table, and stores a summary for each county. Every region and county gets its first request before any gets a second: first those never refused for this video, then the others, the longest waiting first. With more than 24 of them, those left out of the video before go first. A county saved later takes its region's stored answer, with no request. It does this also when the transcript step failed, for the last stored video. Once a run has written them all, later runs do nothing until there is a new video, the saved areas change or a refused county is due again.
2. `GET /areas/{id}/video-summary` returns `{ areaId, video: { title, url, publishedAt }, newestVideo, summary, storms: [{ when, what }], amounts, dependsOn, changed, windAndTemperature, restOfState, state }`. `video` is the one the text is from, and `null` when nothing is stored for the area. `newestVideo` has the same three fields and comes only when the text isn't from the newest video, or there is no text. `summary` is the takeaway, and an empty line is left out. `state` is the name for the "Rest of" label and comes only with `restOfState`. The page shows `summary` alone when an older API sends nothing else, and no "Rest of" line when it doesn't send that one. When anything can be shown it answers from the store at once. Only when nothing is stored for the county or its region does it ask Claude, for the newest video, so an area saved later gets a summary when its Tomer tab is opened, unless the job still [needs the day's requests](#how-the-days-requests-are-shared). The API gives that request 110 seconds, enough for a 50-second try and its one retry. After a failed request it waits 15 minutes before it asks again for that county. It answers 503 `video_summary_unavailable` when the area's point or the stored summaries can't be read.
3. The digest and Claude's `get_area_summary` tool pick the same way and never ask Claude for a summary.

No new summary is made of a video over 7 days old (`MaxAge`).

The request gives Claude the area's region, its corner of the state, its other names and its places, and the same for the state's other regions. The prompt also says that one name can stand for two places: "Red Mountain" beside Revelstoke, Schweitzer or Whitewater is the ski area in British Columbia, not Red Mountain Pass.

The prompt asks for his words only: spoken amounts with their place, doubts and conditions kept, nothing about other states, and nothing about what a storm means for the area that he doesn't say. It also asks for no filler (MEDI-773):

- a takeaway that changes which days to ski;
- the region's name or the one he used, never the county, which he doesn't say;
- an empty field, not a line saying something is missing;
- a unit beside every snow amount, added to a number he says without one only when the transcript makes clear which he means, and otherwise no amount;
- one Storms entry for one system, and dates he only lists together, as "Also listed: Jan 4, Jan 6 to 9";
- no doubt about another state's mountains given as doubt about this area;
- an in-joke said by what it means, or left out;
- dates in place of "tomorrow", "this afternoon" or "the next few days";
- no storm that is over when the reader sees it, unless it was the main event.

The prompt holds two worked examples with made-up transcripts, one with a storm coming and an amount for another region, and one with no storm.

Claude's API holds the answer to a JSON schema (structured outputs), so his quoted words can't make it unreadable. The schema fixes the shape only.

Code then checks every field: plain text, no links, no amount that isn't in the transcript, and no quoted phrase that isn't in it. The amounts it checks are:

- every number in digits, except dates, and every number from ten up in words;
- a smaller number in words with a unit at most three words after it, such as "five more inches". The units are inches, feet, miles, degrees, percent, mph and the metric ones;
- an amount with no number, such as "a foot", "several feet", "a few inches", "double digits" or "teens". He must have said the same one: "half a foot", "3/4 of a foot" and "a foot and a half of snow" don't allow "a foot". "A high degree of confidence" is not an amount, nor is "a degree of certainty" or "of uncertainty", even with a temperature word right after. A part with a count, such as "a half" or "three quarters", still counts with words such as "more" or "fresh" before the unit, as in "two and a half more feet". "A third storm brings inches" is not an amount.

It doesn't check these, so only the prompt guards them: a number he did say but for another place, period or unit, such as the "two" of "two and a half feet"; a number below ten in words with no unit near it; "a half" or another part with a word before the unit that is not on the check's short list (`describing` in `writer.go`), such as "a half or more feet"; words with no amount, such as "feet of snow"; and doubts left out, such as "less than".

**A snow amount with no unit is left out** (MEDI-985, `units.go`): "Kicking Horse: 10 by the close of Jan 9" doesn't say inches or centimeters. The whole sentence goes, or the part before or after a semicolon, and the rest of the line stays. Code never cuts just the number, which would leave words that say something else. When the part to go holds "only", "if", "unless" or "otherwise", the whole line goes: the condition may be on an amount that would stay. A takeaway that loses anything this way is asked for once more, and what is left of it is kept only when the second answer gives no takeaway either, with the first answer's other lines in place of the second's. A storm with no words left drops the Storms line.

Code takes a number for a bare amount by what follows it, such as "by", "at", "of snow", a comma or the end of the sentence. A counted thing ("2 storms", "12 hours"), odds ("50/50", "60-40"), a date, a time, a road, and a wind, temperature or elevation number are not amounts. In Wind and temperature only a number said to be snow counts. It doesn't see an amount with no number and no unit, such as "double digits", or a number followed by a word that is not on its list (`afterBare`). It also doesn't check that an added unit is the right one. Only the prompt guards those.

The transcript's timestamps don't count as spoken numbers. A field over its limit loses whole sentences from its end, so the prompt asks for a few words fewer than the limit.

A How much, How sure, What changed, Wind and temperature or Rest of the state line that only says something is missing, such as "No wind given" or "No amount given for the San Juans", is left out too. Code knows the usual wordings; a line with anything else in it is kept, so "No amount for the San Juans. Statewide, 5 to 9 inches." stays. Only the prompt guards the takeaway, the Storms line and other wordings. An answer that names the county is shown as it is.

A Rest of the state line whose words are all in one of the area's lines is left out. Only the prompt guards the same fact in other words, and words put under the wrong region.

A line that fails is left out. One bad storm drops the whole Storms line, because a list with a storm missing would look complete.

Two steps keep one bad sentence from costing a county its block:

- **A takeaway that fails is asked for once more, in the same run,** after every other region and county had its first request. The second request adds one sentence of Medi's own to the instructions, with the rule that was broken, such as "an amount that is not in the transcript". It never holds the refused words. If that takeaway fails too, or the request does, the lines that passed are stored without a takeaway: the second answer's, or else the first's. An answer with only a Rest of the state line needs no takeaway; when that line fails its check, or the county has no region in Medi's table, it is asked for once more in the same way.
- **"Not covered" is doubted when the same video has a summary for another county in the state.** That answer counts as a failed try, also when the other county got its summary later in the same run, and the next run asks again.

A full answer is about 600 tokens, and about 1,000 with every field at its limit. A video summary may use 5,120 output tokens, because Claude's thinking counts too. When an answer is cut off there, the fields written to their end are kept, after the same checks. An unfinished field is left out, and so is a list of storms that wasn't finished. An answer cut off in its takeaway is asked for once more, like a refused one.

### When a county is refused

Counties that share a request share its refusal and its tries. A try is one or two requests. After a refused try the next hourly run tries again. After two refused tries the job waits at least 3 hours after each, then tries again, until there is a newer video. The runs are at 5 past the hour, so this is often 4 hours. A run that stops because Claude can't be reached is not a try. A run that is out of time (9.5 minutes) still stores the lines of a refused first answer, or else its refused try. An opened page doesn't ask about a county refused twice.

When every line of an answer names the county Claude was asked about, the region's other counties count as refused, and the next run asks about one of them.

### How the day's requests are shared

Video summaries may use 24 of the 40 Claude requests a UTC day (`MaxDailyCalls`). The rest, at least 16, is for Medi's own area summaries. His new video comes out hours after a day's first run, so `budget.go` keeps one pass for it: one request for each saved region, and for each saved county with no region. A saved point whose county could not be looked up counts as one too. With areas in 8 counties of 7 regions, 7 are kept.

| Who asks                                                                     | May use                                                      |
| ---------------------------------------------------------------------------- | ------------------------------------------------------------ |
| The job, for a video published this UTC day                                  | All 24                                                       |
| The job, for an earlier video: first tries, retries and rewrites             | 24 less one pass                                             |
| An opened page, when the newest video is an earlier one                      | 24 less one pass                                             |
| An opened page, for a video published this UTC day                           | 24 less what is still to come of its first pass; then all 24 |
| An opened page, when the job has not got to the newest video                 | None                                                         |
| Any of them from 15:00 in Denver, when the job's last run of the day is over | All 24                                                       |

The same number is kept in the shared 40: work for an earlier video, the daily email and the area pages stop at 40 less what is kept, so they can't spend the new video's pass. For the email and the area pages, a video the job has not counted yet takes what the one before it did. With no video in the last 7 days nothing is kept.

With more than 24 regions and counties, one pass does not fit in a day. Those left out go first for the next video.

The job stores what a pass takes and how much of it is still to come in `videoSummaryRuns/{videoId}` (`asks` and `waiting`), since a page can't look up every saved point. A run that stops at a limit counts as worked.

## Changing the fields

Each stored summary has a format number (`CurrentFormat` in `apps/api/internal/videosummary/videosummary.go`, now 5). A summary with another number, or none, is written again by the next job run, once, inside the daily limits. Until then the page and the email show it as it is. When the new answer can't be used, the old text stays, in the document's `earlier` field, with its format in `earlierFormat`. Raise the number when the fields, their meaning or what the prompt asks for change. The mark that a video is covered holds the number too, so it can't hide old summaries.

A video summary counts in the shared 40 Claude requests a day and in its own limit of 24. A change of format costs one request a region again.

## Why a county has no new summary

The job logs one line, "video summary: a county is done", for each county it gets to, with `video`, `county`, `state`, `outcome` and, in `failed`, each rule an answer broke. It holds no transcript or summary text and no saved point. The API logs the same line when an opened page writes a summary.

| `outcome`                                                   | Meaning                                                                                                                                                    |
| ----------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `written`                                                   | Stored whole, or taken from another county of the region with no request. A rule after "first answer:" was broken only by the answer that was asked again. |
| `written, fields dropped`                                   | Stored without the fields, or the sentences, that `failed` names; without a takeaway when that is the one lost.                                            |
| `refused`                                                   | Nothing could be used, or "not covered" was doubted. The next run asks again; after two tries, a run 3 hours or more later.                                |
| `not covered`                                               | Claude says the video doesn't cover the area's state or region, and no other county in the state has a summary.                                            |
| `written before`, `not covered before` and `refused before` | Nothing was asked: this is what an earlier run or an opened page stored.                                                                                   |

A county with no line was not reached. Its point could not be looked up, or its lookup named no state: the log gives the number of those and the reason, and the next run looks them up again. Or the run stopped first, at a limit or an outage, which the last line of the run says; it counts those counties in `left`. A warning "Claude's answer was cut off at its output limit" comes before the county's line when that happened, and `failed` names the fields that were lost. When the video and the saved areas haven't changed since every county was done and no refused county is due, the run ends with `unchanged=true` and no county lines: look at the earlier runs.

## Settings

The API and the job use `MEDI_ANTHROPIC_APIKEY`, `MEDI_ANTHROPIC_MODEL` and `MEDI_ANTHROPIC_DAILYCAP`. Without the key the job stores the transcript, logs that summaries are off and exits 0.

The job exits 1 when a summary step fails and 0 when a limit stops it. Either way the transcript stays and the next run writes what is missing.

To write a video's summaries again, delete its `videoSummaries` documents in the Firestore console.
