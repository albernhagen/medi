# Model key

On the forecast page's snow field, the model key is a row of chips, one per weather model the forecast returned. Each chip switches its model's line on and off, and opens a short card on what the model is (MEDI-294). Andy asked whether the models were ensembles or AI and wanted a pop-up about each.

## Product

- The chips sit under three labels: Blend (NBM), Conventional (ECMWF, GFS, GEM, ICON, RRFS) and AI (AIFS, AIGFS), from each model's `kind` in the API's answer (MEDI-275). A model missing from the answer has no chip.
- A chip's first button shows a sample of the line, the model's name and its snow total at the stake, or "ended" past the model's last hour. Pressing it hides or shows that line on every chart.
- Its second button, "About <name>", opens a card under the key: kind, grid, range and one or two sentences, from the data check on 2026-12-29. Escape or Close shuts it.
- Every model has its own line on every chart it has data for. The AI models are dashed in the colour of the model they learn from, RRFS is white and dotted, and ICON has a new light violet. Colours and contrast are in `design.md` (Model colours).
- A line stops where its model's data stops, with a "<name> ends" label on the snow total chart. It never drops to zero.
- The shading, the middle line and the "every model has this" fill follow the lines that are on, still from models in consensus only, so AIGFS never moves them. Water and wind have no model lines and keep every model.
- The readings beside each chart list only the lines that are on, and say "Models shown" instead of "All models" when any line is off. The "Snow by day" row, the headline and the snow by model table always use every model: turning a line off changes what the charts draw, not the forecast.
- Which lines are off is kept in the browser's localStorage under `medi.hiddenModels`. When storage can't be read or written, every line starts on and the choice lasts until the page closes. A stored choice always wins on load, even "every line on". The rules are `hiddenAfterLoad` and `toggleAndKeep` in `model-lines.ts`, tested there with a fake store; the component's effect only calls them.

One in, one out: the chips replace the old key, a list of four coloured names and the shading note.

## How it works

- `apps/web/app/forecast/model-lines.ts`: the card text (`MODEL_GUIDES`), the groups, each chip's value, where a line ends and its label's place, and reading and writing the hidden list. No React; tested in `model-lines.test.ts`.
- `apps/web/app/forecast/forecast.ts`: `showOnly` drops the hidden models and works out the shading again from the ones left. `modelKey` gives each of the eight models its own line style; `guessKind` covers an API from before MEDI-275.
- `apps/web/app/forecast/model-key.tsx`: the chips and the card.
- `apps/web/app/forecast/charts.tsx`: `SnowField` holds which lines are off and which card is open, reads the stored choice after the first render, and draws every chart from `showOnly`'s answer.
- `apps/web/app/globals.css`: `--model-icon`, the dashes, and the chips' 44 px buttons.
- Tests: `model-key.test.tsx` (chips, groups, hiding a line, the ends label, the card, styles and the colour token in `design.md`).
