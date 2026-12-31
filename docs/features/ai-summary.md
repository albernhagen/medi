# AI conditions summary

Medi asks Claude for a short morning summary of one area's conditions, plus aspects and elevation bands to ride or avoid, and checks the answer in code before anything is shown (MEDI-182). Each saved area's forecast screen shows it under the summary sentence (MEDI-186). Andy can also run it by hand to compare models.

One in, one out: the section adds no screen, navigation link, setting, store or endpoint. It goes into the existing forecast screen and calls the existing summary endpoint ([area summary API](area-summary-api.md)).

## Product

For one point, the summary has:

- **summary**: at most 3 sentences.
- **ride**: up to a few items Claude suggests, each a set of aspects and bands (below, near or above treeline) with one short reason.
- **avoid**: built in code from the center's forecast, not by Claude: one line for each danger rating of Considerable or higher, then one for each listed problem, such as "Wind Slab: N to E, above treeline. Likelihood possible, size 1 to 2." ([ADR-0117](../architecture/adr/0117-avoid-list-in-code-and-fewer-summary-calls.md))
- **watch**: up to 2 things to keep an eye on today.
- **gaps**: data that is missing or expires before the day is over.

A forecast discussion covers a large area: the Grand Junction office writes for western Colorado and eastern Utah. The summary is told the area's [mountain region](mountain-regions.md), such as the San Juans in southwest Colorado for Red Mountain Pass. It is to use what is said for that region, one of its places or a wider area that holds it, never another region's numbers as the area's own, and to name the area a number is for when only a wider one has it (MEDI-776). The prompt asks this; no code checks it in the answer. An area whose county isn't in the table gets its summary without a region.

When the weather models and the forecaster's discussion disagree on snow or wind, the summary gives both numbers, such as "models 1.5 to 4 in, discussion 4 to 8 in". A model that sends no gusts is missing data, never a calm day.

It can also say what changed over the last 7 days, such as "third day at Considerable" or "first new snow in 5 days" (MEDI-688, [ADR-0308](../architecture/adr/0308-history-in-the-summary-input.md)). The prompt allows the past days for that only: today's danger comes from the current forecast, and a level from a past day is not named unless today's forecast gives it too. With fewer than 3 stored days, or for danger with no current rating, the input says that no trend is available, and the prompt forbids claiming one. Past days never change the suggestions.

The avalanche center's ratings and problems decide the suggestions, in code:

- No ride or avoid items at all without a current avalanche forecast: expired (by its flag or its expiry time at the moment of reading), off-season, no zone, link only, summary only, or no rating for today.
- An aspect and band is taken out of a ride item when the band today is not rated Low or Moderate (Considerable or higher, or unrated), when a listed problem names the aspect in that band, or when a problem lists no aspects Medi can read. If part of an item goes, a fixed reason replaces Claude's.

Places are grouped without losing or adding an aspect or band. Bands with the same aspects are joined; bands that differ stay apart ("N to E, above treeline; NE, near treeline"). Three or four aspects in a row read as a range, five or more as "all aspects except SW and W". A problem whose locations Medi can't fully read says so and points to the center's forecast.

Red Mountain Pass as published on 2026-12-27 (Moderate above and near treeline, Low below; Persistent Slab on NW, N, NE, E, SE and S above and near treeline): a ride item for W near treeline stays, one for S near treeline is dropped. Its avoid list is one line: "Persistent Slab: all aspects except SW and W, near and above treeline. Likelihood possible, size 1 to 2."

## On the forecast screen

The summary is in two views (MEDI-707). Overview has its paragraph, the label below and when it was made, in quiet text under "Next storm". The Avalanche view has an "AI summary" section under the danger, with the rest. The storm's sentence, which Medi builds in code, stays as it is, so the screen still says what matters when there is no AI summary. Plain text: no card and no warning colours.

- **Only for a saved area.** Each part waits for the saved areas the page already asks for. For a point that isn't one of them, or when they can't be read, it shows nothing and makes no summary request. It also shows nothing when the weather forecast didn't load.
- **Ready:** on Overview the summary, the label and when it was made (in the area's time zone); in the Avalanche view the Ride and Avoid lists (one line for each group of slopes, with the reason), a "Watch:" line and the gaps in one plain line ("Gaps in the data: ...").
- **The label**, fixed in code and shown in both views, on Overview even when there are no suggestions: "Suggestion, not safety guidance. Read the full forecast from {center}", linked to the center's forecast. The center's name comes from the page's avalanche forecast; without one it reads "the avalanche center". The link may be http, as some centers' own pages are. If the API's link isn't http or https, it is dropped and the summary still shows; the label then links to the page's avalanche forecast link, or to nothing.
- **No avalanche ratings on the page** (the lookup failed, or the center gives only a link, a text summary or no rating): the summary shows, the Ride and Avoid lists don't, and one sentence says why. Suggestions never show without the center's own ratings.
- **Expired avalanche forecast:** when the page's avalanche forecast has expired, by its flag or its expiry time, the summary and suggestions are hidden and one sentence says why, whatever the API sent.
- **Daily limit or a failed Claude call** with a stored summary: the stored summary shows, with when it was made and why it is the last one. The API sends a stored summary only while its avalanche forecast is current.
- **One plain sentence each,** in the Avalanche view, for loading, no summary yet, the daily limit with nothing stored, unavailable, and a call that didn't load. Overview leaves its paragraph out, and only says when it is loading. The rest of the forecast renders as normal in every case.
- **No Claude key on the API** (`not_configured`): no section.

The summary loads on its own, up to 45 seconds, so it never holds up the rest of the page.

## Run it by hand

```sh
cd apps/api
export MEDI_APP_USERAGENT="medi-local (+https://example.org/contact)"
export MEDI_ANTHROPIC_APIKEY=...   # from your password manager; never commit it
go run ./cmd/summarize -lat 37.8989 -lon -107.7128                        # MEDI_ANTHROPIC_MODEL, default claude-haiku-5-5
go run ./cmd/summarize -lat 37.8989 -lon -107.7128 -model claude-sonnet-5-5
```

It prints the model, the point, whether the avalanche forecast is current, the input and output token counts, then the summary, ride, avoid, watch, gaps and any suggestion the safety check dropped with its reason. An answer that fails the check prints the token counts and the reason on stderr, and exits 1. Each run calls the weather and avalanche sources once, looks up the point's location, then the county of the rounded point for its mountain region, and sends one Claude request (two if the first fails and is retried). It doesn't read Firestore, so its summary has no past days.

## Architecture

All of it is in `apps/api/internal/summary`, the domain package:

- `prompt.go`: `SystemPrompt` and `NewRequest`. The bundle ([summary input bundle](summary-input-bundle.md)) goes in the user message as compact JSON between `<source_data>` and `</source_data>`, after one line with Medi's clock in the area's time zone.
- `history.go`: the last 7 days in the bundle, the days in a row for each current problem, and whether a trend is available.
- `place.go`: groups aspects and bands and writes them in words. The daily email's "Where:" lines use it too.
- `avoid.go`: builds the avoid list from the danger ratings and problems.
- `conditions.go`: `ParseConditions` (shape, lists, limits, no links or markup), `ApplySafety` and `CurrentDanger` (the rules above), and `Writer`, which runs the three in order over the `Summarizer` port.

On the web server, in `apps/web/app/forecast`:

- `ai-summary-view.ts`: `summaryShown` turns the API's answer, the page's avalanche forecast and the time into what the section shows, with every sentence and the label in code.
- `ai-summary.tsx`: `AiSummarySlot`, which `page.tsx` places in each view; its `part` picks the paragraph or the suggestions. It matches the point to a saved area, then calls `loadAreaSummary` in `load.ts`, which calls `getAreaSummary` in `lib/medi-api-client.ts`. The model's text is rendered as React text, never as HTML.

`apps/api/cmd/summarize` builds the same services the API uses and the Claude adapter, and prints the result. Security: [ai-summary](../security/ai-summary.md).
