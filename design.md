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
