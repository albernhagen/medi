# Design

How Medi's screens look and behave. Agents follow it on every ticket that changes a UI; when a ticket contradicts it, an interactive session asks and an unattended build records the conflict as a deviation. The project owner edits this file: the andy-intelligence baseline writes it once and never overwrites it.

Andy approved this look on 2026-12-24 from a design mock. The values below are that mock's values. Where this file says "Medi's choice", the mock did not set a value and the rule was picked to match the rest.

## Where the ideas come from

Each section below names its source. The sources are:

- **Overmorrow**, a minimal Material 3 weather app: the flat, quiet layout with few colours and no decoration.
- **OpenSnow**: comparing many weather models, and showing the low, middle and high totals over the forecast range.
- **SpotWX**: hourly charts stacked on one time axis, with the spread between models and the freezing level.
- **The North American Public Avalanche Danger Scale** (the five-level scale US and Canadian avalanche centers publish) and the **avalanche.org API**: the danger colours, numbers and words.
- **Medi's product notes** (`docs/product/research.md`): the fields borrowed from Apple Weather and NOHRSC, and the rule that ride and avoid suggestions are not safety guidance.

The author of this file did not open Apple Weather, NOHRSC or the Dribbble shots the brief lists, so nothing here cites them directly.

## Layout

Sources: Overmorrow for the flat sections; SpotWX for stacking charts on one time axis.

- Sections sit on the ground colour, separated by a 1 px rule. No cards, shadows or gradients.
- Spacing is on a 4 px grid (Medi's choice; every value below fits it).
- Works from a 360 px phone screen up, with no horizontal scrolling.

**Phone, from 360 px**

- One column, 16 px side padding, 28 px between sections.
- Order: area name, one-sentence summary, avalanche danger, snow by day, hourly charts, avalanche problems, forecast discussion, sources.

**Desktop, at 1280 px**

- 40 px side padding. A main column of 744 px and a side column of 400 px, with a 56 px gap.
- Area name and summary run across the top, over both columns.
- Main column: snow by day, then the hourly charts.
- Side column: avalanche danger, avalanche problems, forecast discussion.
- Between phone and desktop widths, use the phone order in one column until both columns fit at their full widths (Medi's choice). Above 1280 px, keep the columns at their widths and centre them.

**Charts**

- Hourly charts share one time axis and stack in one column, so an hour lines up across every chart (SpotWX).
- Snow by day shows the low, middle and high total across models, not one number (OpenSnow). The middle is the median.
- The spread between models is a band in range shading; the middle is a line in ink (SpotWX, OpenSnow).
- The freezing level is a line in quiet text on the temperature or elevation chart (SpotWX). Gridlines use the rule colour.
- Colours, line widths and drawing rules for every chart are in [Charts](#charts).

## Type

Source: Overmorrow's single typeface and few sizes.

- One family: Barlow (Google Fonts, SIL Open Font License), self-hosted through `next/font` so pages make no requests to other sites.
- Two weights: 400 (regular) and 600 (semibold).
- Four sizes, as size / line height in px:

| Use                                           | Size / line height | Weight |
| --------------------------------------------- | ------------------ | ------ |
| Area name                                     | 44 / 48            | 600    |
| Section headings and the one-sentence summary | 22 / 28            | 600    |
| Body                                          | 16 / 24            | 400    |
| Notes, axis labels and captions               | 13 / 20            | 400    |

- Use 600 at body or note size for emphasis, such as a danger word (Medi's choice). Don't add sizes or weights.
- Numbers in tables and charts use tabular figures so columns line up (Medi's choice).

## Colour

Source: Overmorrow for the neutral base with one accent; the avalanche danger scale and the avalanche.org API for the danger colours.

Colours are named tokens (CSS variables), never hard-coded per component. Each token has a light and a dark value.

| Token                            | Light     | Dark      |
| -------------------------------- | --------- | --------- |
| Ground (page background)         | `#F7F9FA` | `#101B22` |
| Raised (phone navigation bar)    | `#FFFFFF` | `#15222A` |
| Ink (main text)                  | `#12222C` | `#E9F0F3` |
| Quiet text                       | `#4A5D68` | `#A3B4BD` |
| Rule and gridline                | `#D3DDE2` | `#2B3C46` |
| Range shading (spread in charts) | `#DFE8EC` | `#22343E` |
| Link and focus                   | `#0B6377` | `#7CCBE0` |

Contrast, measured with the WCAG formula: ink on ground is 15.4:1 (light) and 15.2:1 (dark); quiet text on ground is 6.5:1 and 8.2:1; link on ground is 6.5:1 and 9.6:1; quiet text on range shading is 5.5:1 and 6.0:1.

There are no separate success or warning colours. Errors use ink text with a plain sentence (see States), so that red and orange stay with danger ratings (Medi's choice).

### Avalanche danger

The five levels of the North American Public Avalanche Danger Scale. The colours are the same in both themes.

| Level | Word         | Colour    | Text on it      |
| ----- | ------------ | --------- | --------------- |
| 1     | Low          | `#55B64F` | Ink `#12222C`   |
| 2     | Moderate     | `#F4E500` | Ink `#12222C`   |
| 3     | Considerable | `#FF9933` | Ink `#12222C`   |
| 4     | High         | `#E32321` | White `#FFFFFF` |
| 5     | Extreme      | `#231F20` | White `#FFFFFF` |

- Levels 1 to 4 are the colours the avalanche.org map-layer API returns in Medi's sample (`apps/api/internal/avalanche/testdata/nac_map_layer_response.json`). Extreme is not in the sample; check it against the danger scale before the first screen ships.
- Text on each colour meets 4.5:1: 6.3, 12.4, 7.6, 4.6 and 16.3 to 1 for levels 1 to 5.
- On dark, Extreme is almost the ground colour (1.1:1), so it gets a 1 px outline in dark quiet text `#A3B4BD` (Medi's choice of outline colour; 7.6:1 against the swatch).
- Danger colours are used only for danger ratings. Never use them for anything else, such as errors, temperatures or snow amounts.
- A danger colour always appears with the level number and the word, such as "3 Considerable". Colour is never the only cue.
- "No rating" (the API's level -1) shows the words "No rating" in quiet text with no danger colour (Medi's choice).

## Charts

Sources: OpenSnow for model comparison and the low, middle and high totals; SpotWX for stacked hourly panels on one time axis. Values are from the approved mock unless marked **New**. New items are not in the mock and need Andy's review.

Model comparison is the heart of the forecast, so every chart follows these rules.

### Model colours

| Model             | Light     | Dark      | Line |
| ----------------- | --------- | --------- | ---- |
| NBM               | `#12222C` | `#E9F0F3` | 3 px |
| ECMWF             | `#2A63C9` | `#4A86E8` | 2 px |
| GEM               | `#22A58F` | `#2FB59C` | 2 px |
| GFS               | `#B8327F` | `#C4418F` | 2 px |
| Every other model | `#8597A1` | `#6F838E` | 2 px |

- NBM is drawn in ink, the same as the ink token.
- All other models share one grey and one legend entry, "Other models".
- A model keeps its colour on every chart. Never give a model a green, yellow, orange or red that could be read as a danger rating, and never reuse a danger colour here.
- Show at most four named lines on a chart, at 360 px width as well. Every other model appears only in the range shading.
- Colour is never the only cue: each named line is labelled with its model name (see Hourly charts), and the legend lists the same names.
- Contrast against the ground, measured with the WCAG formula: ECMWF 5.3:1 and 4.9:1; GFS 5.2:1 and 3.7:1; GEM 2.9:1 and 6.8:1; grey 2.9:1 and 4.4:1 (light and dark). GEM and grey in light are under the 3:1 that WCAG asks of graphics. The direct labels carry the meaning there; check these two values before the first chart ships.

### Range and middle

- Range shading (the token) runs from the lowest to the highest model. Draw it behind every line.
- An unnamed line in ink is the middle (median) of all models. A note under the chart heading says so, in the note size: "Shading runs from the lowest to the highest model. The unnamed line is the middle of all models."
- **New, ensemble percentiles:** when a chart shows ensemble members, draw two nested bands instead of one. The outer band, 10th to 90th percentile, uses range shading. The inner band, 25th to 75th percentile, uses the rule colour, so it needs no new colour. The median stays the unnamed ink line. The note reads: "Light band: 10th to 90th percentile of ensemble members. Darker band: 25th to 75th." Band edges have no outline. Ensemble bands and model min to max shading never share one chart.

### Snow by day

- One column per day. Above it: the day name, then the range in inches, such as "0.7 to 7.9 in". Below it: high and low temperature in °F.
- In the column, a rounded range bar (full-radius ends) in range shading runs from the lowest to the highest model.
- Each named model is a dot on the bar, 10 px wide, at a fixed horizontal position within the column, in the same order for every day (NBM, ECMWF, GEM, GFS). The dot's height gives the value. Other models are not dotted.
- A day with no snow says "No snow" in quiet text and draws no bar or dots.

### Hourly charts

- Stacked panels share one time axis, top to bottom: snow total by model, temperature, hourly snowfall water, wind and gusts. The time labels sit under the last panel only.
- One scale per panel. Never put two scales on one panel.
- **Snow total:** one line per named model, plus the range shading and the middle line. At the right end of each line, a label with the model name and its value, such as "ECMWF 6.2 in". Labels that would overlap are moved apart vertically, with a short 1 px connector from the line end to the label.
- **Temperature:** the lines follow Model colours. A dashed 1 px line at 32°F in quiet text, labelled "32°F".
- **Hourly snowfall water:** bars, in inches of water.
  - Snow bars are `#7FA9BC` (light) and `#5B8CA2` (dark), solid fill.
  - **New, rain:** rain bars use the quiet text token (`#4A5D68` light, `#A3B4BD` dark) with a diagonal hatch: 1 px lines at 45 degrees, 4 px apart, on no fill. Snow is solid and rain is hatched, so the two read apart without hue. Mixed hours stack with snow at the bottom. A key under the panel names both: "Snow" and "Rain".
  - Snow bar contrast against the ground is 2.4:1 (light) and 4.8:1 (dark). The bars are large shapes with an axis and a key, but check the light value before the first chart ships.
  - Danger colours are never used for precipitation.
- **Wind and gusts:** wind is an ink line, 2 px. Gusts are a grey line (the "Other models" grey), 2 px. The area between them is range shading. Small arrows above the panel, one every 3 hours, point the way the wind blows toward, 12 px wide, in ink. The panel's text summary gives the direction as a compass word.
- Units are inches, °F and mph. Write the unit once on the axis or label, not on every tick.
- Gridlines are 1 px solid rules in the rule colour. No dashed gridlines (the 32°F line is the only dashed line).

### Small screens and credit

- Chart labels are never smaller than 13 px, including at 360 px width. Nothing scrolls sideways: charts take the column width. If labels do not fit, show fewer of them, never smaller ones.
- At 360 px, the same four-line limit holds. Show fewer time labels rather than smaller ones.
- Attribution: "Weather data by Open-Meteo.com", linked to Open-Meteo, with "CC BY 4.0" linked to the licence, sits once in the page footer. It is not repeated on each chart.
- Every chart has a text summary or table (see Accessibility).

## Components

Source: Overmorrow for the plain navigation and controls; the avalanche danger scale for the danger block.

Reuse the existing components before adding one; a new one joins the shared set. Buttons, inputs, lists and dialogs look and behave the same everywhere.

**Navigation**

- Four items: Forecast, Avalanche, Discussion, Areas.
- Desktop: a 64 px top bar. The current item has a 2 px ink underline.
- Phone: a bottom bar on the raised colour, each item an icon above its label.
- The theme switch (light, dark) sits at the top right on both.

**Controls**

- At least 44 px tall, with a 6 px corner radius and a 1 px border in the rule colour.
- Focus: a 2 px ring in the link and focus colour, 2 px outside the control (Medi's choice).

**Danger block**

- A mountain outline cut into three elevation bands, each band filled with its danger colour.
- Beside it, three rows, one per band, top band first: number, word and band name, such as "3 Considerable, Above treeline".
- The center's own band names are used as published.

**Avalanche problem**

- An aspect and elevation rose: eight compass directions around three rings, with above treeline at the centre and below treeline on the outside. Affected parts are filled in ink; the rest are outlined in the rule colour (Medi's choice of fill).
- Beside it: the problem name, likelihood and size, in the center's words.

**Sources**

- Each quoted block ends with the source's name, when it was issued or when it expires, and a link to the original page.

## States

- Every screen that loads data has a loading, empty and error state, each with one plain sentence.
- When an avalanche forecast has expired or has not been published, say so in one sentence and show no danger colour.
- Destructive actions ask for confirmation or can be undone.

## Accessibility

- WCAG 2.2 AA: text contrast at least 4.5:1, every control usable by keyboard, a visible focus ring.
- Every input has a label; every image that carries meaning has alternative text. The danger block and rose carry their meaning in text beside them, so the drawing can be hidden from screen readers.
- Charts have a text summary or table for screen readers (Medi's choice).
- Respect reduced-motion settings.

## Tone

Sources: OpenSnow for leading with the model range; the avalanche.org API terms and Medi's product notes for quoting sources and labelling suggestions.

- Open each area with one plain sentence that says what matters and how sure the models are. For example: "Friday brings the snow, but models disagree on how much: 0.7 to 7.9 inches, with 3.1 in the middle."
- Quote the avalanche center and the NWS word for word. Name them, show when the text was issued or when it expires, and link to the original.
- Never reword a danger rating.
- Label ride and avoid suggestions as suggestions, not safety guidance.
- Plain, short, active sentences; name things the way skiers and riders do.
- Errors say what happened and what to do next; no blame, no jargon.
