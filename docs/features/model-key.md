# Model key

On the forecast page's snow field, the model key is one row of checkboxes, one per weather model the forecast returned. A checked box means that model's line is drawn on every hourly chart. The key sticks under the dated day band while the hourly charts are on screen, and each chart names its own lines at their right ends (MEDI-294, MEDI-422). Andy asked to turn models on and off and found the earlier key, a wrapping row of chips above the charts, hard to read once he scrolled down.

## Product

- The row lists the models alphabetically by name: AIFS, AIGFS, ECMWF, GEM, GFS, ICON, NBM, RRFS (MEDI-868). A model missing from the answer has no box.
- The readings beside each chart, the stake card and the snow by model table (its Average row last) use the same order. It never follows the values, so one model's number stays in one place while the stake moves; a model with no value at that hour keeps its row with a dash.
- Each model has a checkbox with a sample of its line (colour and dash, as drawn), its name, and an "About <name>" button. Unchecking a box hides that line on every chart; checking it shows it again.
- Pressing a model's name leaves only that model on. Pressing it again while it is the only one on turns every model back on. "Show all" at the row's end turns every model on; it is disabled while every model is already on.
- The About button opens a card over the charts: kind, grid, range and one or two sentences, from the data check on 2026-12-29. Escape or Close shuts it.
- The key sits in the sticky block with the stake row, under the day band, so it stays in view at every chart on phone and desktop. It is one line, 60 px tall, and scrolls sideways inside itself when the models don't fit; the page doesn't scroll sideways at 360 px. Opening a card doesn't change its height.
- Each chart with model lines (snow total, snow depth, temperature) prints each drawn model's short name at the right end of its line, in the line's colour, moved apart so no two overlap. When the names can't fit, or more than five lines end within 12 px, only the highest and lowest lines are named. A line that stops early is named where it stops, "<name> ends", and never drops to zero.
- Every model has its own line on every chart it has data for. The AI models are dashed in the colour of the model they learn from, RRFS is white and dotted, and ICON has a light violet. Colours and contrast are in `design.md` (Model colours).
- The shading, the middle line and the "every model has this" fill follow the models that are on, still from models in consensus only, so AIGFS never moves them. The shading note sits above the hourly charts until the [likely range](probability-view.md) is drawn, whose key takes its place (MEDI-654). Water and wind have no model lines and keep every model.
- The readings beside each chart list only the models that are on, and say "Models shown" instead of "All models" when any is off. The 14-day strip, the headline and the snow by model table always use every model: turning a model off changes what the charts draw, not the forecast.
- One choice covers every chart; there is no choice per chart.
- **The choice is kept with the account** (MEDI-428), so it shows on every device. Each press is saved at once, and the charts change without waiting for it. Of several quick presses, the last one is always saved last. Two devices: the later save stays.
- **The charts open with the account's choice**, and a hidden line never shows first. "Every model on" is a choice too. A model Medi adds later shows for everyone, and a saved model the forecast doesn't return is ignored.
- **The browser keeps a copy**, in localStorage under `medi.hiddenModels`. It is used while the account has no choice, or when the account's can't be read. Without either, every model is on. It reaches the account at the next press.
- **A save that fails**, also with no connection or at the [rate limit](rate-limit.md), leaves the charts as chosen. A line under the row says "Not saved to your account. This page keeps your choice. Change a model to try again." When the session has ended it says to load the page again. The line goes once a save works. Loading the page again shows what the account has.

One in, one out (MEDI-428): the account's choice takes the place of the browser's as the one that counts. It adds two routes and one field on the user's document, and no screen. The browser's copy stays for when the account can't be read.

One in, one out (MEDI-422): the checkbox row replaces the MEDI-294 chips and their group labels. The snow total each chip showed at the stake is gone from the key; the readings beside the snow total chart already give each model's total.

## API

Both routes need a sign-in, and take the account only from the token. Errors are `{"error", "code"}`.

| Route               | Body                          | Success                                                                                              |
| ------------------- | ----------------------------- | ---------------------------------------------------------------------------------------------------- |
| `GET /chart-models` | none                          | 200 `{"hidden": ["EcmwIfs"]}`: the models that are off; `null` when the account never saved a choice |
| `PUT /chart-models` | `{"hidden": ["GfsSeamless"]}` | 200, the same body. `[]` shows every model                                                           |

- **Refused, and nothing is saved** (400): more than 20 models, or an id that is not 1 to 64 letters and digits (`invalid_models`); no list, or a body that can't be read or is over 4 KB (`invalid_request`).
- **Database down:** 503 `chart_models_unavailable`.

Security notes: [chart-models.md](../security/chart-models.md).

## How it works

- `apps/api/internal/chartmodels`: the rules for a choice and the `Store` port. `firestorechartmodels` keeps it in the field `hiddenModels` on `users/{uid}`, with a write that names only that field ([ADR-0950](../architecture/adr/0950-chart-models-on-the-account.md)). Routes: `apps/api/cmd/api/chartmodels.go`.
- `apps/web/app/forecast/load.ts`: `loadSavedModels` reads the choice, started together with the forecast and only for Charts. `page.tsx` waits for it, at most 5 seconds. `chart-models-action.ts` is the server action that saves one.
- `apps/web/app/forecast/model-lines-session.ts`: the choices made in one browser tab. It sends one save at a time, and keeps the last choice over any answer the web server asked for before that save ended, such as a page Back shows again. An answer for another account drops the tab's choices.
- `apps/web/app/forecast/model-lines.ts`: the card text (`MODEL_GUIDES`), the one order every list of models uses (`byName`), what a name press does (`pressName`, `nameAction`, `allOn`, `onlyOn`), where an early line ends and its label's place (`endLabels`), which names each chart prints and where (`lineNames`), and reading and writing the hidden list (`hiddenAfterLoad`, `toggleAndKeep`, `keep`). No React; tested in `model-lines.test.ts` with a fake store.
- `apps/web/app/forecast/forecast.ts`: `showOnly` drops the hidden models and works out the shading again from the ones left.
- `apps/web/app/forecast/model-key.tsx`: the checkbox row, Show all and the card.
- `apps/web/app/forecast/charts.tsx`: `SnowField` holds which models are off and which card is open, starts from the account's choice or else reads the browser's after the first render, puts the key in the sticky block (`field-sticky`) with the stake row, and draws every chart from `showOnly`'s answer. `LineLabels` draws each chart's line names.
- `apps/web/app/globals.css`: the sticky block, the key row's fixed height and sideways scroll, its 44 px targets, and the line names' colours.
- Tests: `model-key.test.tsx` (the row, checked boxes, name labels, the sticky block, hiding a line, the ends label, line names on each chart, the card, styles), `model-lines.test.ts` (the rules), `model-key-account.test.tsx` and `model-lines-session.test.ts` (the account's choice and its saves), and `e2e/chart-models.spec.ts` in a real browser. In the API: `chartmodels_test.go` in `cmd/api` and in `internal/chartmodels`, and `firestorechartmodels_test.go`. With the emulator up: `FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go test -tags integration ./internal/chartmodels/firestorechartmodels/`.
