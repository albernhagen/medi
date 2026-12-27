# AI conditions summary

Medi asks Claude for a short morning summary of one area's conditions, plus aspects and elevation bands to ride or avoid, and checks the answer in code before anything is shown (MEDI-182). Users see nothing yet: the only caller is a command Andy runs by hand to compare models.

## Product

For one point, the summary has:

- **summary**: at most 3 sentences.
- **ride** and **avoid**: each item is an aspect (N, NE, E, SE, S, SW, W, NW), a band (below, near or above treeline) and a one-sentence reason.
- **watch**: up to 2 things to keep an eye on today.
- **gaps**: data that is missing or expires before the day is over.

When the weather models and the forecaster's discussion disagree on snow or wind, the summary gives both numbers, such as "models 1.5 to 4 in, discussion 4 to 8 in". A model that sends no gusts is missing data, never a calm day.

The avalanche center's ratings and problems decide the suggestions, in code:

- No ride or avoid items at all without a current avalanche forecast: expired (by its flag or its expiry time at the moment of reading), off-season, no zone, link only, summary only, or no rating for today.
- A ride item is dropped when its band today is not rated Low or Moderate (Considerable or higher, or unrated), when a listed problem names its aspect in that band, when it is also in avoid, or when a problem lists no aspects Medi can read.

Red Mountain Pass as published on 2026-12-27 (Moderate above and near treeline, Low below; Persistent Slab on NW, N, NE, E, SE and S above and near treeline): a ride item for W near treeline stays, one for S near treeline is dropped.

## Run it by hand

```sh
cd apps/api
export MEDI_APP_USERAGENT="medi-local (+https://example.org/contact)"
export MEDI_ANTHROPIC_APIKEY=...   # from your password manager; never commit it
go run ./cmd/summarize -lat 37.8989 -lon -107.7128                        # MEDI_ANTHROPIC_MODEL, default claude-haiku-5-5
go run ./cmd/summarize -lat 37.8989 -lon -107.7128 -model claude-sonnet-5-5
```

It prints the model, the point, whether the avalanche forecast is current, the input and output token counts, then the summary, ride, avoid, watch, gaps and any suggestion the safety check dropped with its reason. An answer that fails the check prints the token counts and the reason on stderr, and exits 1. Each run calls the weather, avalanche and location sources once and sends one Claude request (two if the first fails and is retried).

## Architecture

All of it is in `apps/api/internal/summary`, the domain package:

- `prompt.go`: `SystemPrompt` and `NewRequest`. The bundle ([summary input bundle](summary-input-bundle.md)) goes in the user message as compact JSON between `<source_data>` and `</source_data>`, after one line with Medi's clock in the area's time zone.
- `conditions.go`: `ParseConditions` (shape, lists, limits, no links or markup), `ApplySafety` and `CurrentDanger` (the rules above), and `Writer`, which runs the three in order over the `Summarizer` port.

`apps/api/cmd/summarize` builds the same services the API uses and the Claude adapter, and prints the result. Security: [ai-summary](../security/ai-summary.md).
