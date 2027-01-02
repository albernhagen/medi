# Design

How Medi's screens look and behave. Agents follow it on every ticket that changes a UI; when a ticket contradicts it, an interactive session asks and an unattended build records the conflict as a deviation. The project owner edits this file: the andy-intelligence baseline writes it once and never overwrites it.

Andy chose this look on 2026-12-25, after comparing two versions of the forecast screen. It replaces the look approved on 2026-12-24. On 2026-12-29 Andy asked for the logo and styling to come from the clean Medi logos: the palette went from navy and cobalt to black, white and neutral greys. The other values below come from the version Andy chose. Where this file says "Medi's choice", that version did not set a value and the rule was picked to match the rest.

## Where the ideas come from

Each section below names its source. The sources are:

- **Overmorrow**, a minimal Material 3 weather app: the flat, quiet layout with few colours and no decoration.
- **OpenSnow**: comparing many weather models, and showing the low, middle and high totals over the forecast range.
- **SpotWX**: hourly charts stacked on one time axis, with the spread between models and the freezing level.
- **The North American Public Avalanche Danger Scale** (the five-level scale US and Canadian avalanche centers publish) and the **avalanche.org API**: the danger colours, numbers and words.
- **Medi's product notes** (`docs/product/research.md`): the fields borrowed from Apple Weather and NOHRSC, and the rule that ride and avoid suggestions are not safety guidance.

The author of this file did not open Apple Weather, NOHRSC or the Dribbble shots the brief lists, so nothing here cites them directly.

## Layout

Sources: Overmorrow for the flat sections; SpotWX for stacking charts on one time axis; Andy's request of 2026-12-30 for the area page's sub nav and views.

- Sections sit on the ground colour, separated by a 1 px rule. No cards, shadows or gradients.
- Spacing is on a 4 px grid by default. The measured widths and heights in this file are the exceptions and are used as written.
- Works from a 360 px phone screen up, with no horizontal scrolling.
- Content is at most 1240 px wide, including 32 px side padding (16 px on phones), and is centred above that.

**The area page's eight views (MEDI-706, MEDI-707, MEDI-757, MEDI-811)**

Andy asked on 2026-12-30 for a sub nav and a less overwhelming area page, and said to build it without a review. On 2026-12-31 Andy wrote: "putting NWS forecast discussion (if available) and Tomer on their own tabs might be nice. And renaming weather to something like 'charts' or 'detail' or if you have a better name?" Medi told Andy it would use Charts. The other view names, their order and what Overview holds are Medi's choice. The page is a header, a sub nav and one view at a time. `docs/features/area-views.md` has how it works. Where a later section of this file places something differently (such as the "On this page" row of jumps), this part wins.

**Header**

- The area name, once. Beside it, a saved area has one Manage button, which opens Refresh, Edit elevations, Rename, Delete and the full address in place. A place that isn't saved has "Save this area" and Refresh there instead (on a phone, Save is in the Save bar, under Components).
- One quiet line: the elevation, the county and state or province, and when the weather forecast is from: "11,018 ft · Ouray County, Colorado · Weather forecast from Thu, Dec 31, 2:17 AM MST (3 hours ago)" (MEDI-756, Andy 2026-12-31). It is the only forecast time in the header or the top bar.
- Under it, only when they apply: the elevation switch (not in Charts, which has it over the charts) and a note about old data.

**Sub nav**

- One row of links under the header, in this order: Overview, Charts, Avalanche, Discussion, Tomer, Snowpack, Maps, History. Overview opens first. A view with nothing for the point has no link: Discussion shows only with a weather office text or a town forecast, Tomer for every saved area (MEDI-907). An address that names a view the point lacks opens Overview.
- Each link is at least 48 px tall and 44 px wide, 16 px, weight 600, in quiet text, its name on one line. The current one is in ink with a 3 px ink bar under it. A 1 px rule runs under the row, and the bar stays on it at a larger text size.
- **Danger chip:** beside "Avalanche", on the same line at every width, today's highest danger as its number on its colour, 14 px, weight 700, with no word (MEDI-850). This is Andy's exception to the number-and-word rule under Avalanche danger, for this tab only, and it replaces MEDI-791's "Keep the number and word" here. Andy on 2026-12-31: "i think it should just be like `Avalanche 3` with the 3 color coded and remove considerable? Obviously you get full detail when reading it all." Screen readers still hear the word: the link is named "Avalanche, danger 3 Considerable". Nothing without a current rating for today. Its place is as wide as one chip from the first paint, so the names after it don't move when the rating arrives. A tab that waits for an answer holds its place the same way. When the answer is none, the space closes.
- **Phones:** eight tabs are wider than the screen. One row, never two, scrolls sideways inside itself, with a 32 px fade at each cut-off edge. The current link is brought fully into view on load and after a press. The page itself never scrolls sideways.
- **A press** moves the bar to the pressed link and puts loading shapes in place of the view, both at once, whatever the answers take (MEDI-922, Andy: "if I click a tab on an area like avalanche it's a long delay before it changes screens"). The header, the sub nav and the danger chip stay while the view loads.
- **Pinned:** the sub nav sticks to the top of the screen. Above 1000 px the area name joins it. Only one bar is pinned at a time: the hourly charts' stake row pushes the sub nav out as it arrives, and the sub nav returns above and below the charts. A view chosen from the pinned bar opens at its top, still pinned.
- The links work without JavaScript. The stake row then doesn't stick.

**Views**

Each view's sections, in this order on every width:

| View       | Sections                                                                                                                                                                        |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Overview   | Warning lines, "right now" readings, "Avalanche danger" (short) and "Next storm", "14 days, day by day", the percent-of-normal line                                             |
| Charts     | "Hour by hour" (the snow field, full width), "Snow by model". For an area with two or three elevations, "By elevation" goes first                                               |
| Avalanche  | Weather warnings in full, "Avalanche danger" (avalanche warnings first, problems last), the AI summary's suggestions, "What the avalanche center says", "Recent reports nearby" |
| Discussion | "What the weather office says" (for a Canadian point, the town forecast)                                                                                                        |
| Tomer      | "What Chris Tomer says"                                                                                                                                                         |
| Snowpack   | "Snowpack this season", then "Nearby stations and places": the station table, the places                                                                                        |
| Maps       | NOAA's snow depth or snow water, or the avalanche zones, with the snow stations on top                                                                                          |
| History    | "History", then "Forecast accuracy"                                                                                                                                             |

- **What the avalanche center says:** the bottom line shows and "Read the full forecast" opens the rest in place: its discussion, problem notes and CAIC's Regional Discussion.
- **What the weather office says:** the key messages show, or its first section when it has none, then the rest under "Read the full discussion", which starts open because the reader chose this view (MEDI-757). Each discussion section's heading sits in a 216 px column, its text beside it, at most 70 characters a line.
- **What Chris Tomer says (MEDI-408):** a quiet line with the video's time and link, then the takeaway at 18 px and weight 600, then a label with its text for each thing he talks about, in this order: Storms, How much, Rest of the state, How sure he is, What changed, Wind and temperature (MEDI-667). The label for the rest of the state names it, such as "Rest of Colorado" (MEDI-775). A label sits in the 216 px column with its text beside it, and above its text on a phone. A line with nothing to say is left out, and so is a takeaway Medi could not check: the lines then follow the time line directly, with no word about it (MEDI-772). Every saved area has the tab, with the newest summary Medi has, however old (MEDI-907, Andy on 2026-12-31: "Even if it's a couple days old, it should still show the last information and just date it appropriately"). Above the time line, a video older than yesterday's is named by its day: "From his video of Mon, Dec 28. Medi has no newer summary for this area yet." Under it, a newer video without a summary is a link with its day. With none stored: "No summary for this area yet." and that link. Never that he said nothing.
- **Footer, under every view:** Sources, closed, listing what that view used; the Open-Meteo credit, always shown; and the Light and Dark switch and the Inches and Metric switch (MEDI-901).

**Overview**

The day's answer in about three phone screens. A part with no data is left out, with no dash and no empty heading.

1. **Warning lines:** a line for each warning in effect, in ink: its name in bold and how long it runs. One "Read the warning" link opens the full text in Avalanche.
2. **Right now:** up to four readings: temperature, wind, sky and snow on the ground. Four across, two by two at 700 px and narrower. One freshness line under them: the snow station's reading when there is one, else the weather forecast.
3. **Avalanche danger and Next storm:** two equal columns with a 64 px gap above 1000 px; at 1000 px and narrower, danger then storm. With no avalanche section, "Next storm" takes the whole row.
   - Danger: one quiet line with the center, zone, issue and expiry times and a link to the original. Today and tomorrow side by side, each band a numbered chip in its danger colour, the word and the band. In the evening a rating from a forecast that ended says so in quiet text under its heading (MEDI-885). Then a line per problem: name, likelihood, size and slopes. No drawings. A link opens Avalanche.
   - Next storm: the headline at the summary sentence size, the snow type word, the detail sentence, a quiet line about other snow, then a saved area's AI summary as one paragraph. Links to Charts and, when the point has them, to Discussion ("What the weather office says") and Tomer ("What Chris Tomer says") sit side by side where they fit.
4. **14 days, day by day:** pressing a day opens Charts with the snow stake on it. At 700 px and narrower each day is a row, not a card, without the snow type word, gust or model count (MEDI-707). That replaces what the part below says for those widths.
5. **Percent of normal:** the season's snowpack in one line that opens Snowpack.

**Length:** at most 3,000 px tall at 390 px wide, and 1,600 px tall at 1280 px wide. There is almost no room left, so a part added to Overview has to win its height back.

**Adding to a view**

- A new section declares its view in `apps/web/app/forecast/page-sections.ts`.
- A view never holds more than four readings or links in one group. Tables, the charts' per-model readings and lists of stations, places or reports are data and aren't counted (Medi's choice).
- What explains a section goes in one closed "How to read this" disclosure per section, at its top. What names a colour, a line or a number stays in view. Two exceptions. The 14 days' snow bar is explained inside that section's disclosure (MEDI-851; the snow bar rule under "14 days, day by day"). And (MEDI-654, approved by Andy as a mock on 2026-12-30) the likely range in Charts has a second one, by the first chart that draws it, which is always open above 700 px and open the first time on a phone.

**By elevation (MEDI-653, approved by Andy as a mock on 2026-12-30)**

- One table on the ground, no fills. Above 700 px a row per elevation, highest first; at 700 px and narrower a column per elevation, with the measures as rows. Never a sideways scroll.
- An elevation is a button with the shared outline: its feet in bold, then its name in quiet 14 px text. The one shown has a 2 px border in the link colour and `aria-pressed`. A press on any of its cells does the same.
- Snow for the next 24 hours is at the large single reading size, 3 and 7 days at the reading size, the rest at body size. Headings are quiet 14 px text.
- Wind is one cell across every elevation with "same at all elevations" in quiet text.
- "★ Default" in ink marks the default. "Make default" is a text button in the link colour, 44 px tall.
- **The switch:** "Charts at" and one joined row of 44 px buttons in 14 px bold, highest elevation first, the pressed one filled: with the link colour in the header, white on the field. In Charts it is the first line of the pinned block, and it adds 48 px to that block's height.
- No danger colours, also not for "Above freezing".

**14 days, day by day (MEDI-298)**

- On the ground, above a 1 px rule. A quiet note under the heading says why later ranges narrow, with today's sunrise and sunset.
- Each day has the shared button outline (1 px rule border, 6 px radius, at least 44 px tall), not a raised card: no fill and no shadow. Pressing anywhere on it moves the stake, except on the snow type word, which is a button of its own. The stake's day has a 2 px border in the link colour and `aria-pressed`.
- 7 across above 1000 px, 5 to 1000 px, 3 to 700 px, 2 at 480 px and narrower.
- In order: weekday and date, the snow range at the day range size, a 4 px bar of the day's snow on a rule-coloured track, the snow type word, the sky word, the light ("Flat light, 80% cloud", the word in ink and the rest in quiet text, MEDI-661), high and low, peak gust, and "N of M models" in quiet text.
- **The snow bar (MEDI-851):** it grows from zero, solid link colour to the day's low end, then 70% of the link colour mixed with the rule colour to the high end (at least 3 to 1 on the track in both themes). All the days shown share one scale, 0 to the largest high end rounded up to a whole 5″, and never less than 10″. "No snow" is the empty track. The same bar is on cards and phone rows. One sentence in the section's "How to read this" says what it is and names the scale's top.

**Snow field rows**

- Each row is a reading column and the chart. The reading column is 216 px wide, and 176 px from 701 to 1000 px.
- At 700 px and narrower, the reading sits above its chart, with the four model readings side by side.

## Logo

Source: the clean Medi logos Andy supplied (`apps/web/app/brand/`), and the black plate Andy uses for the project.

- **Wordmark:** three slanted bars running into MEDI. In the top bar, 22 px tall, in ink on the ground. It replaces the word "Medi" as the link home.
- **Plate:** the wordmark in white on a black tile with a white outline, the same in both themes. At most 320 px wide, above the heading on the sign-in page, where it is the only logo: the top bar is hidden there.
- **Icon:** the bars and the M in white on a black tile (`apps/web/app/icon.svg`).
- Black and white only. Never recolour, stretch or retype it, add no outline beyond the plate's own, and don't use the slanted bars as decoration elsewhere.

## Type

Source: Overmorrow's single typeface and few sizes.

- One family: Sofia Sans (SIL Open Font License), a variable font, self-hosted so pages make no requests to other sites.
- Sofia Sans Semi Condensed only for the day snow ranges, so "0.7–7.9″" fits a 360 px screen.
- Tabular figures everywhere, so numbers line up.
- **Snow, water and snow depth always carry their unit (MEDI-424, Andy 2026-12-29).** Inches are the double prime with no space: 35″, 0.5″. A range writes the mark once, after its higher end: 9–15″. Never " in" and never a bare number. Metric, for an account that chose it in the footer (MEDI-901) or that Medi picked it for, is on every signed-in page but the owner's and in the daily email: the forecast page (MEDI-898), its Maps view (MEDI-811), the Areas page, the add-place sheet and the elevation editor (MEDI-899), the Alerts page's snow amounts (MEDI-901) and the email (MEDI-900). It is centimetres with a space (89 cm, 23–38 cm) and millimetres for water (11 mm). Rounding: one decimal under 1 inch, whole inches above, unless a place says otherwise. `apps/web/lib/units.ts` is the one formatter; the email's plain-text part writes a straight quote (35"). In metric the Areas and forecast pages also write whole °C, km/h, metres (3,358 m) and kilometres, the Maps view metres and kilometres, and a metric email writes gusts in km/h. A page is never half in one and half in the other, but for words quoted from a forecaster. In inches, feet, mph and °F are unchanged.
- **Snow is the headline number; water is what it is made from (MEDI-426, Andy 2026-12-29).** Never show a water total and a snow total as two equal headings. Water that fell as snow reads "Water in it: 0.8″". A chart or table of water is titled "Water (rain and melted snow)", and its note says in one sentence why it is smaller: "Water is smaller than snow because an inch of water makes about 10 to 20 inches of snow." No bare snow ratio on a day card: the snow type word stands for it.
- On the web, screen readers hear the unit in words: "9 to 15 inches". The visible 9–15″ is hidden from them and visually hidden words stand in. In the email, the overview table's snow cells have the words as their accessible name; the per-area weather lines are plain text with the mark, to keep a large email inside the mailers' size limit.
- The device's own fixed-width font only for tables inside an NWS forecast discussion, which the office lays out for fixed-width text (Andy, 2026-12-26). It is not downloaded. Body size on desktop, 14 px on a phone, so the usual table fits without scrolling.
- Nothing is smaller than 14 px.

Sizes as desktop / phone (phone is 700 px and narrower). One number means the same size on both.

| Use                    | Size (px) | Weight | Notes                                 |
| ---------------------- | --------- | ------ | ------------------------------------- |
| Area name              | 56 / 44   | 800    | Line height 1, letter spacing -0.02em |
| Summary sentence       | 26 / 21   | 600    | Line height 1.25                      |
| Storm detail sentence  | 18        | 400    | Line height 1.4                       |
| Section heading        | 28 / 24   | 750    |                                       |
| Row heading            | 18        | 700    |                                       |
| Avalanche center quote | 20 / 18   | 400    |                                       |
| Body                   | 16        | 400    |                                       |
| Notes and axis labels  | 14        | 400    |                                       |
| Day range              | 28 / 16   | 800    | Sofia Sans Semi Condensed             |
| Reading at the stake   | 17        | 700    |                                       |
| Large single reading   | 26 / 22   | 750    |                                       |

- An area name over 20 characters is 28 px on phones instead of 44, so a 40-character name fits on two lines at 360 px (MEDI-280).

## Colour

Source: the logo for black, white and greys; Overmorrow for the few colours with one accent; the avalanche danger scale and the avalanche.org API for the danger colours.

Colours are named tokens (CSS variables), never hard-coded per component. Each token has a light and a dark value.

**On the ground**

| Token                              | Light     | Dark      |
| ---------------------------------- | --------- | --------- |
| Ground (page background)           | `#FFFFFF` | `#0C0D0E` |
| Ink (main text)                    | `#0A0A0A` | `#F4F4F5` |
| Quiet text                         | `#55575C` | `#B6B8BE` |
| Rule                               | `#D5D6DA` | `#35373C` |
| Link, focus and rose fill          | `#1747B5` | `#9CC9FF` |
| Raised (phone navigation bar), New | `#FFFFFF` | `#18191C` |

- **New (Medi's choice):** the raised colour for the phone navigation bar, with a 1 px rule on top so it reads apart from the ground in light, where both are white.

**The snow field and the footer**

| Token                            | Light     | Dark      |
| -------------------------------- | --------- | --------- |
| Snow field (the full-width band) | `#17181B` | `#1F2124` |
| Footer                           | `#0A0A0A` | `#000000` |

- Footer text is white, footer quiet text `#C4C6CC`, footer links `#B9D6FF`, in both themes.
- On the field, in both themes: text white, quiet text `#D2D4D9`, gridlines white at 20%, range shading white at 12%, focus ring white.
- **Night (MEDI-301, Medi's choice):** `--field-night`, black at 50% over the field, so `#0C0C0E` in light and `#101112` in dark. It marks sunset to sunrise on the hourly charts, behind the data.

**Measured contrast** (WCAG formula, light and dark):

- Ink on ground: 19.8 and 17.7 to 1.
- Quiet text on ground: 7.2 and 9.8 to 1.
- Link on ground: 8.1 and 11.3 to 1.
- White on the field: 17.8 and 16.1 to 1.
- Quiet text on the field: 12.0 and 10.9 to 1; over range shading 8.4 and 7.5 to 1.
- Over night: white 19.5 and 18.9 to 1, quiet text 13.2 and 12.7 to 1, the dimmest model line (GFS) 7.9 and 7.6 to 1, all well over the 3:1 lines need. Night against the bare field is 1.1 and 1.2 to 1: a quiet column, never the only cue for the hour, which the stake reading writes.
- Footer quiet text on the light footer: 11.6 to 1.

There are no separate success or warning colours. Errors use ink text with a plain sentence (see States), so that red and orange stay with danger ratings (Medi's choice).

### Avalanche danger

The five levels of the North American Public Avalanche Danger Scale. The colours are the same in both themes.

| Level | Word         | Colour    | Text on it      |
| ----- | ------------ | --------- | --------------- |
| 1     | Low          | `#55B64F` | Ink `#0A0A0A`   |
| 2     | Moderate     | `#F4E500` | Ink `#0A0A0A`   |
| 3     | Considerable | `#FF9933` | Ink `#0A0A0A`   |
| 4     | High         | `#E32321` | White `#FFFFFF` |
| 5     | Extreme      | `#000000` | White `#FFFFFF` |

- These are the colours the avalanche.org map-layer API returns. Levels 1 to 4 are in Medi's sample (`apps/api/internal/avalanche/testdata/nac_map_layer_response.json`); Extreme was read from the API for 2021-01-27 and 2021-02-17.
- Text on each colour meets 4.5:1: 7.7, 15.1, 9.3, 4.6 and 21.0 to 1 for levels 1 to 5.
- On dark, Extreme is almost the ground colour (1.1:1), so it gets a 1 px outline in dark quiet text `#B6B8BE` (Medi's choice of outline colour; 10.6:1 against the swatch).
- Danger colours are used only for danger ratings. Never use them for anything else, such as errors, temperatures, snow amounts or the snowpack's percent of normal (a low snowpack isn't a rating).
- A danger colour always appears with the level number and the word, such as "3 Considerable". Colour is never the only cue. Two exceptions. The area page's sub nav shows the number alone on its colour beside "Avalanche" (MEDI-850, Andy; see Area page, Sub nav). A day in History shows the number alone, and only the colour where a day is under 26 px wide: the legend in the same panel has each number and word, and each day has both for screen readers (MEDI-701; see History).
- "No rating" (the API's level -1) shows the words "No rating" in quiet text with no danger colour (Medi's choice).
- **On the Areas map's base map (MEDI-516, Claude's starting values):** a zone is its danger colour at 45% over the base map, with a 1 px outline in quiet text, under the base map's labels so town names stay readable. "No rating" is the outline with no fill.
- **Avalanches on the Areas map (MEDI-695, Claude's starting values):** no danger colour is used. Each dot is 12 px across for size 1 to 28 px for size 5, 10 px with no size, with a 2 px outline. Natural is ground with an ink outline, a person the link colour with an ink outline, explosives ground with a link outline, and another or unreported trigger quiet text with a ground outline, so fill and outline tell them apart without hue. The dot whose card is open has a 5 px outline. A group is an ink circle with its count in ground at 14 px. The key draws the dots on the map's light ground in both themes. Under the map, the rose's cells are the link colour at 25, 50, 75 or 100% of the largest count, and the months are bars in the link colour on a rule-coloured track, each with its count. On a phone the filters are a sheet on the raised colour with a 1 px rule on top, above the navigation and at most half the screen tall; an avalanche's card takes its place.
- **Official places on the Areas map (MEDI-847, Claude's starting values):** one the user hasn't saved is an open dot, 6 px across with a 1.5 px outline, smaller than Maps' 8 px and 2 px because there are hundreds. No names beside them. Saved areas are drawn on top.
- **Base map in dark theme:** the base map is OpenFreeMap's light "liberty" style in both themes; no dark OpenFreeMap style was confirmed on its quick start page. The map's own colours (pins, outlines, the clicked point) use the light values over it in both themes, so they stay readable on the light base.

## The snow field

Sources: OpenSnow for model comparison and the low, middle and high totals; SpotWX for stacked hourly rows on one time axis.

Model comparison is the heart of the forecast. The snow field is a full-width band in the snow field colour that holds every model chart. Snow is drawn as white snow on it.

### Model colours

The same in both themes, on the field.

| Model | Token           | Colour    | Line                       |
| ----- | --------------- | --------- | -------------------------- |
| NBM   | `--model-nbm`   | `#FFFFFF` | 3 px, solid                |
| ECMWF | `--model-ecmwf` | `#6FBCFF` | 2 px, solid                |
| GEM   | `--model-gem`   | `#7DF5C0` | 2 px, solid                |
| GFS   | `--model-gfs`   | `#FF74BD` | 2 px, solid                |
| ICON  | `--model-icon`  | `#D4B0FF` | 2 px, solid                |
| RRFS  | `--model-nbm`   | `#FFFFFF` | 2 px, dotted (2 on, 3 off) |
| AIFS  | `--model-ecmwf` | `#6FBCFF` | 2 px, dashed (6 on, 4 off) |
| AIGFS | `--model-gfs`   | `#FF74BD` | 2 px, dashed (6 on, 4 off) |

- **MEDI-294:** every model gets its own line on every chart it has data for. Each AI model takes the colour of the model it learns from, dashed. ICON's light violet is the one new token. A model Medi doesn't know is drawn in field quiet text.
- Model lines are only drawn on the field, never on the ground colour.
- A model keeps its colour and dash on every chart. Never reuse a danger colour here.
- Colour is never the only cue: each model's value is written as text in the reading column beside its chart, each line is named at its right end, and the key names each line with its dash.
- Contrast on the field (light and dark): NBM and RRFS 17.8 and 16.1 to 1, ECMWF and AIFS 8.7 and 7.9 to 1, GEM 13.3 and 12.1 to 1, GFS and AIGFS 7.2 and 6.5 to 1, ICON 9.7 and 8.8 to 1 (6.8 and 6.0 over range shading). Over range shading the lowest is GFS and AIGFS, 5.0 and 4.5 to 1.
- **Known limit:** RRFS's white dots look like the middle line's. The middle's dots are round and 5 px apart; RRFS's are square and 3 px apart, and the key and readings name it.

### Model key

**MEDI-294, MEDI-422.** One row of checkboxes, one per model the forecast returned, in alphabetical order by name (MEDI-868, from Andy's message of 2026-12-31 quoted under Stake card), with "Show all" at the row's end.

- **Where:** in the sticky block with the stake row, under the dated day band, so it is in view at every hourly chart on phone and desktop, and lets go after the last chart. The block has the field colour and a 1 px field grid line under it.
- **One line, one height:** the row never wraps. It is 60 px tall and scrolls sideways inside itself when the models don't fit, so the page never scrolls sideways at 360 px. Opening a card never changes its height.
- **Each model:** a checkbox (20 px, in a 44 px target) with a sample of the line in its colour and dash, then the model's name in bold, then an "About <name>" button, all in one item with a 1 px field grid outline and the 6 px radius. A checked box means the model is drawn on every chart. An unchecked model's name goes quiet and struck through, and its sample fades.
- **Name press:** pressing a name leaves only that model on ("Show only ECMWF"). Pressing it again while it is the only one on turns every model back on ("ECMWF: show all models").
- **Show all:** a 44 px button with a 1 px outline in field quiet text; quiet and disabled while every model is on.
- **About card:** opens over the charts under the row: the name, then kind, grid and range ("Blend, 2.5 km grid, 11 days."), then one or two sentences on what the model is. One card at a time; Escape or Close shuts it. Black `#0A0A0A` with a 1 px outline in field quiet text and white text, like the stake card.
- **One choice for every chart.** There is no choice per chart. The shading, the middle line and the "every model has this" fill follow the models that are on, from models in consensus only; the shading note sits above the hourly charts until the likely range is drawn, whose key takes its place (MEDI-654). The readings beside each chart list only the models that are on. The 14-day strip, the headline and the snow by model table always use every model: turning a model off changes what the charts draw, not the forecast.
- **Which models are off is kept with the account** (MEDI-428), and the charts open with it. While the account has no choice or it can't be read, the device's copy (localStorage) is used, else every model is on.
- **A save that fails:** one line of small white text under the row, in the sticky block: "Not saved to your account. This page keeps your choice. Change a model to try again." It goes when a save works. Nothing is said while saving or once saved.

### Line names

**MEDI-422.** Each chart with model lines (snow total, snow depth, temperature) names its own lines, so a reader never has to scroll back to the key.

- A line that runs to the chart's right edge has the model's short name at the right edge, level with where the line ends, in the line's colour (14 px, with a 3 px rim of the field colour so it reads over other lines).
- Names move up or down just enough that no two overlap, and stay inside the chart.
- When they can't fit, or more than five lines end within 12 px of each other, only the highest and lowest lines are named; the key names the rest.
- A line that stops early is named where it stops, "<name> ends", in its colour.
- A name never sits on other text at the right edge: the scale's labels, the freezing label, or an "ends" label there. It moves to the nearest clear place a line away, and a name with no clear place is left out; the key still names its line.
- On a phone the pinned block shows the stake's date and time without the "Snow stake hour" label (it stays for screen readers), on one 44 px line with the Release button's room (MEDI-622), so the block is about 195 px of a 640 px screen.

### Rows

- The section heading is "Hour by hour" (MEDI-301). Beside it, a three-way choice: 3 days, 7 days, 14 days. Each option is at least 44 px tall, 14 px bold, with a 1 px outline in field quiet text; the chosen one is white with field-colour text. The group has the 6 px radius at its ends and wraps under the heading at 360 px. With no saved choice it is 7 days above 700 px and 3 days at 700 px and narrower; the choice is kept on the device (localStorage). A range longer than the data shows every day there is.
- **On phones, sideways (MEDI-916):** Andy on 2026-12-31: "I also need a way on mobile to scroll the charts horizontally". At 700 px and narrower the choice is how many days fit on the screen, and a sideways swipe on any hourly chart reaches every day the page has. At 14 days it all fits and nothing scrolls. The rest of this part is Medi's choice.
  - **One position:** the day band, the weather and light row, the chance cells and every open chart move in the same frame. Headers, readings, the model key and the page stay put. A chart opened later opens there too.
  - **More this way:** a 32 px fade in the field colour at each edge with days beyond it, as on the area tabs. It is never over an edge label.
  - **At rest** the charts stand on a whole hour. Each vertical scale then fits the days on screen; it never changes while they move. Row heights never change.
  - **A day pressed on Overview** opens in the middle of the screen, and the days choice stays as it was.
- Rows share one time axis, midnight to midnight over the chosen days, with a line at each midnight. Top to bottom: the stake slider with the model key under it (they stick together), the weather and light row (MEDI-427, MEDI-661), the chance of snow by day (once the chances load), snow total, snowfall per 6 hours, temperature, freezing level, wind gusts, sky, snow depth (when a model has it). MEDI-303 set this order, from `docs/product/redesign.md`. The day band under the slider shows the days; no row under the last chart repeats them. The time scale, the day band, the slider and every chart follow the range. Above 700 px a stake past the end of a newly chosen range moves to its last hour; on a phone it stays, on or off the screen.
- At 14 days the day band writes two letters and the date, "Tu 29", with 1 px padding, so each cell fits about 23 px at 360 px at the usual 14 px size. Cells never scroll sideways by themselves: each keeps its share of the charts' width and clips.
- **Night:** every chart has a column in `--field-night` from each sunset to the next sunrise, and before the first sunrise, drawn first so the gridlines and data sit over it. A date with no sunrise or sunset has no column rather than a guessed one.
- Above the hourly charts, one quiet sentence: "Past about day 5 the models step every 3 to 6 hours, so later days read as blocks, not exact hours."
- **Chart groups:** each chart is a group whose header is one button (`aria-expanded`), at least 44 px tall, across the reading column: the chart's name at row heading size, its reading at the stake, a short quiet note, and a chevron (down open, right closed). Closed, only the header shows, so the reading stays in view. Snow depth is closed at first (MEDI-303), the rest open, Sky included (MEDI-621); which are closed is kept on the device.
- One scale per row. Never put two scales on one row.
- Units are inches, °F and mph, or cm, °C and km/h for an account on metric, whose ticks are round metric numbers, never converted ones: 10, 20 cm (MEDI-898). Write the unit once on the axis or label, not on every tick: the top tick reads "10″". Readings beside the charts carry the unit on each value ("NBM 8.5″").
- Gridlines are white at 20%.
- **Edge labels (MEDI-622):** every label held at a chart's edge keeps that edge at every hour: the scale's on the right, or on the left where "Freezing, 32°F" or "This point" has the right; line names on the right; the sky's row names on the left. They are drawn last, over the stake's line, pole and dots, with a rim in the field colour. While the charts scroll on a phone they stay at the screen's edge, and each line's name stays level with its line there; an "ends" label goes with its line (MEDI-916). The stake card never covers one. The snow total's note keeps one place too, but the card may pass over it and over an "ends" label.
- **Day ranges:** for each day, the day name, the lowest to the highest model in inches ("0.7–7.9″"), and the high and low temperature. "No snow" or "No data" when that is the case.
- **Weather, 24 px tall, always open (MEDI-427):** one cell per 3 hours from local midnight, each with an 11 px plain SVG symbol in `--on-field`: Clear (sun), Partly cloudy (small sun behind a cloud), Cloudy, Fog (three lines), Light snow (one flake), Snow (two), Heavy snow (three), Rain (three slanted drops), Rain and snow (a drop and a flake), Thunder (a bolt). Night cells use the moon for Clear and Partly cloudy. When 3 hours is narrower than 12 px, a cell covers 6, 12 or 24 hours, so a symbol never overlaps the next. When the forecast starts or ends mid-cell and that first or last cell is narrower than 12 px, it joins its neighbour. Each cell's accessible name is its day, hours and condition, "Fri 3 AM to 6 AM: Light snow"; a cell with no data has no symbol. The reading at the stake is the condition in words, then "Chance of precipitation 80%" when the page has it. No header button and no stake card: the row is short and the reading column says it.
- **Light, 12 px tall, 4 px under the weather symbols (MEDI-661):** the row's heading is "Weather and light". One cell per symbol, from pale to dark: Bluebird is `--band-inner`; Mixed sun is `--band-outer`; Flat light is `--band-outer` at 75%; Socked in is `--band-outer` at 55% with diagonal stripes in the field colour. Against the field that is 13.5, 7.4, 4.7 and 3.1 to 1 in light, and 12.2, 6.8, 4.4 and 3.0 to 1 in dark. Night cells have only `--field-night`; a daytime cell with no data is bare. Never a danger colour. The key, 12 px swatches with the four words, sits in the reading column under "Light: Flat light": two by two, and on one line on phones. "What the light words mean" is closed under the last chart.
- **Snow total, 300 px tall (230 px on phones):**
  - A thin 1.5 px white line at the lowest model, labelled under it "Every model has at least this much" ("Every model has this" on phones). MEDI-303 replaced the solid white block.
  - Range shading from the lowest to the highest model.
  - A dotted line for the middle (median) of all models.
  - A line per model on top. A line stops where its model's data stops, with a small "<name> ends" label there; it never drops to zero.
  - The scale starts at 0 to 10″, or 0 to 25 cm in metric, and grows for bigger storms.
  - **Other elevations (MEDI-653):** a 1.5 px line in field quiet text for each other elevation's average, with its feet written on the line. This elevation's average is the dotted line in 4 px dots, and shows with the likely range too. Both have a rim in the field colour so they read over the bands.
  - Once the likely range has loaded (MEDI-300, MEDI-654), its bands sit behind the model lines in place of the lowest-model line, the range shading and the dotted middle line.
- **Snow depth, 128 px tall (MEDI-190):** in both views, the same model lines, dots and stake card in the model colours, over range shading from the lowest to the highest model. No pole and no likely range. The scale starts at 0 and rounds up to at least 10″, with steps that fit up to 200″. Readings in whole inches. A model with no depth at all has no line or reading; when no model has depth, the row is left out. One quiet line in the reading column says the depths are each model's estimate for its grid square, not a measurement.
- **Snowfall per 6 hours, 112 px tall (MEDI-303):** for each 6-hour block from local midnight, a pale bar (white at 35%) to the highest model in consensus and a bright white bar to the lowest. The reading gives the range, "Water in it: about 0.20″, at 12 to 1", and "rain up to 0.05″" when a model has rain in the block. It replaced water per hour.
- **Temperature, 128 px tall:** the same model lines and range shading, a dashed white line labelled "Freezing, 32°F", and feels-like as one dotted white line (MEDI-303). When the chosen runs have temperature, the likely range sits behind the lines in place of the shading (MEDI-854), and the freezing and feels-like lines get a rim in the field colour so they read over the bright band. When the range has loaded but those runs have no temperature, the shading stays and the reading column says "Shading: the lowest to the highest model." (MEDI-654).
- **Freezing level, 128 px tall (MEDI-303):** a line per model that sends it, and a dashed white line at the point's elevation labelled "This point, 11,122 ft". The note says rain can reach the point where a line is above the dashed one; past the models' range the reading says so.
- **Wind gusts, 148 px tall (MEDI-303):** a gust line per model that sends gusts, the models' middle wind as a 3 px white line, and the direction in words at the stake. A note names the models with no gusts. Arrows above the row point the way the wind blows. When the chosen runs have gusts, their likely range sits behind the lines.
- **Sky, 70 px tall (MEDI-303), open at first (MEDI-621):** three rows of cells for cloud at high, middle and low levels, one cell per 3 hours, white with more opacity for more cloud; an hour with no value has no cell. The reading is Mostly clear, Partly cloudy, Mostly cloudy or Overcast, then chance of precipitation, humidity and visibility.
- A large readout that is zero, such as "0.0″", is drawn at the reading size, not the summary size.

### Snow stake

- A pole on the snow total chart, marked every inch, or every 5 cm in metric, in black and white. It continues as a 2 px white line through the other rows: dashed (6 on, 4 off) while the time follows the pointer, solid while it is pinned (MEDI-622). The pole looks the same either way.
- A dot in each model's colour, with a black outline, marks that model's value on the stake.
- The stake moves with a labelled slider, by dragging on the charts, by hovering with a mouse, and with the keyboard. The slider thumb lines up with the stake.
- **On a phone with days off screen (MEDI-916):** a sideways drag on a chart scrolls the charts and leaves the time alone, so the time is picked by a tap or the slider. At 14 days the drag moves the stake. The slider covers the hours on screen. An arrow key goes past the last of them, and a thumb let go there brings in the next day. A time scrolled off the screen stays chosen, and a pin stays: the line goes with it, the date and time above still name it, and the thumb waits at the nearest hour shown.
- **Pinned time (MEDI-622):** a click or a tap on a chart pins that time on every chart, so the reader can move to the values without changing them. A click elsewhere moves the pin; Escape, a click on the pinned marker or Release lets the time follow the pointer again. Enter on the slider pins and releases. While pinned, "Pinned" in quiet 14 px text and a Release button (44 px tall, 1 px outline in field quiet text, 6 px radius) show under the stake's date and time, or beside them on a phone. Their room is always kept, so pinning moves nothing.
- **When it is drawn (MEDI-819):** Andy asked on 2026-12-31, "When I remove hover from charts should the cross section line and labels remove so I can just see the overall chart and info?", and the answer was yes. So the pole, the line, the dots and the stake card show only while the reader is on a time, on every chart at once, with a 150 ms fade, or none with reduced motion. The touch, keyboard, pinned and loading rules are Medi's choice.
  - **Mouse:** they show while it is over an hourly chart or dragging from one, and hide when it leaves.
  - **Pinned:** they stay wherever the pointer is, until the pin is released.
  - **Touch:** they stay after a tap, or a sideways drag that moves the stake, until Release, a tap on the pinned marker or a tap outside the charts. That tap also releases the pin. A chart, its header and the stake row count as the charts, and so do the chance cells while a swipe can move them; the readings beside a chart don't.
  - **Keyboard and slider:** they show while the keyboard's focus is in the charts block, from the stake row to the last chart, and hide when it leaves. Dragging the slider shows them until a press elsewhere, or until a mouse has passed over a chart.
  - **On load** they are hidden, except on a day chosen in another view (`day` in the address), until the reader's first move away.
  - **Always shown:** the slider and its thumb, the date and time in the stake row, the readings beside each chart, the marked day in the 14 days, and the charts themselves with their edge labels. The chosen hour stays, so the readings still have one.
- **Stake card:** above 700 px, each chart shows its values in a small card at least 14 px from the stake: the hour, then each model's colour, name and value, in alphabetical order by name (MEDI-868; Andy on 2026-12-31: "The ordering of labels on the charts changes to what's on top at any given point but makes it impossible to scroll and watch them. They must be in a constant order (probably alphabetical)"). The order never follows the values, so a row keeps its place as the stake moves, and a model with no value at that hour keeps its row with a dash. The readings beside each chart and the snow by model table use the same order. Black `#0A0A0A` with a 1 px outline in field quiet text, with white 14 px text and a 6 px radius. It moves to the left of the stake before it reaches the labels at the right edge, and stays between the labels at both edges (MEDI-622). A chart too narrow for that, up to about 900 px of screen for the widest labels, has no card at any hour; its values stay in the reading column. Phones have no card, because the readings sit right above each chart.
- The readings beside each chart always show the stake's hour, drawn or not.
- It starts at the hour the snow is mostly done: 11 PM Friday in the sample. **New (Medi's choice):** the general rule is the last hour of the day with the most snow.
- For screen readers, the slider announces the day and hour, and the readings are text, so the drawings are hidden from screen readers.

### The likely range

**Approved by Andy on 2026-12-26 (MEDI-69), from screenshots of the live page.** When a chart shows the many runs of the models, draw two nested bands instead of one. The outer (wide) band runs from the 10th to the 90th percentile, the inner (bright) band from the 25th to the 75th. The median stays the middle line. Band edges have no outline. These bands and the lowest-to-highest model shading never share one chart.

Band colours (Medi's choice, MEDI-91), the same in both themes, on the field:

| Token       | Colour    | Use                                           |
| ----------- | --------- | --------------------------------------------- |
| Band outer  | `#80A8F2` | 10th to 90th percentile                       |
| Band inner  | `#D2E1FC` | 25th to 75th percentile                       |
| Band middle | `#0A0A0A` | The median, a 3 px line over a white 6 px rim |

- Contrast on the field (light and dark): outer 7.4 and 6.8 to 1, inner 13.5 and 12.2 to 1. Inner on outer is 1.8 to 1, so the two bands differ by lightness, and their edges are always also written as text.
- The median is black, 8.3 to 1 on the outer band and 15.0 to 1 on the inner. Its white rim keeps it visible on the bare field, where black alone is 1.1 and 1.2 to 1.
- Tick labels keep their field-colour rim, so they stay readable over the bands.
- The band edges live in one place (`BANDS` in `apps/web/app/forecast/probabilities.ts`) and the colours in three tokens (`--band-outer`, `--band-inner`, `--band-middle`).

### The likely range's words and place

**MEDI-654, approved by Andy as a mock on 2026-12-30, replacing MEDI-300's two checkboxes.** Andy on the old words: "I also don't know what this is. Assuming this is the probabilities?"

- **Always on.** Once it has loaded, the range is drawn behind the model lines on the snow total, on temperature when the runs have it (MEDI-854) and on gusts when they have them. No checkbox hides the range or the lines; the model key still switches single models. Other charts show lines only.
- **Words.** Never "ensemble", "chance bands" or "percentile" in text a reader sees or hears. An ensemble is a model family, named as its model ("GFS", "ECMWF AI"), and its members are runs.
- **Key,** under the first open chart that draws the range, in view: "Most likely: half of the runs land here" (bright band), "Possible: 8 in 10 runs" (darker band), "Middle run" and "Each model's main forecast".
- **"How to read this"** follows the key, in 14 px text at most 70 characters wide. Above 700 px it is plain text, always there. On phones it is a disclosure, open the first time on that device and closed after that. In it, "Likely range based on" and a select: "All model families" first, then each family with its runs ("GFS, 31 runs"). The select is 44 px tall with a 1 px outline in field quiet text and a 6 px radius. The choice is kept on the device.
- With the snow total closed, the key and the explainer move to the next open chart with the range: temperature, then gusts, then the chances.
- **Readings at the stake:** "Most likely 3.1–7.0″" and "Models say 0–9.2″" ("Models shown say" while a model is off). A low end of zero is a plain 0.
- **Above the hourly charts,** one quiet line: "Likely range from all model families, 185 runs.", that it is loading, or why it isn't there. A failure another try can fix has a "Try again" button (44 px, 1 px outline), which goes quiet and ignores presses while it runs. The others give the next step in words and no button.
- **Chance of snow by day:** three rows under the day band for 1, 6 and 12 inches, called 2.5, 15 and 30 cm in metric. Each row's label says the chance on the stake's day, "1″ or more: 22% on Thu Feb 19". Each day's cell is as wide as its day on the charts: the chance in white, weight 700, over a 4 px bar, white for the chance on a 20% white track. No danger colours. A dash where the runs don't cover the whole day.
- **Adjusted chances (MEDI-339):** when a station factor changes the chances, the three rows are labelled "Raw" and three more follow, labelled "Adjusted for terrain", with a quiet explanation naming the factor and the station. Adjusted numbers are 14 px like raw ones (nothing is smaller) but weight 400, so raw stays the main figure, and they are never shown without it. With no factor, only the raw rows show.
- **Adjusted range (MEDI-633):** with the adjusted chances, a row headed "Snow total, adjusted for terrain" follows the snow total. Its chart is the snow total's, on the same scale, with the adjusted bands and no model lines, since those are raw. The two sets of bands never share a chart. It opens and closes with the snow total.
- In the section's own "How to read this", a note that the runs use a coarse grid (about 25 km) and can miss local mountain effects, and a second one that the range and the chances sit around each model's main forecast (MEDI-853).

### Nearby stations and places

**MEDI-306.** A station table and a place list, on the ground under the snow by model table, full width. With the season's snowpack below it, it is the only measured snow on the page; everything in the field is a model's estimate. `docs/features/nearby-stations-and-places.md` has the words.

- **Station table:** the snow by model table's look. The station's name is a link-coloured button, with its elevation, distance and the reading's freshness line in quiet text under it. A dash for a missing value.
- **On phones** (700 px and narrower) a station stacks: its name, then its six values in two rows of three, each under its label in quiet text. Nothing scrolls sideways.
- **Places:** a row each, with the name as a link, its kind, elevation, distance and direction in quiet text, and Save at the right. Save becomes "Saved" in quiet text.
- **States, one sentence each:** loading, failed and none in range, for the table and the list on their own.

**A station's last 30 days (MEDI-192)** open under its row, one at a time:

- Lead with the newest reading and its date at the large single reading size: "44″ on Sat, Dec 26". Under it, the change over 7 days in body text: "Up 3″ in 7 days", "Down 2″ in 7 days" or "No change in 7 days". Leave the change out when either day has no reading.
- One quiet note names the station, its distance and elevation, and how far above or below the point it sits: "Red Mountain Pass SNOTEL, 0.5 miles away at 11,060 ft, 62 ft below this point." It says depth at the point can differ with elevation, wind and aspect, and links to the station's page.
- **The chart, 160 px tall:** plain SVG in a box of the snow field colour. Solid white from 0 up to each day's depth, one column per day, 30 days. A day with no reading is a gap, never 0; a 2 px white line marks 0 under each day that has a reading, so a reading of 0 still shows. The scale starts at 0, rounds up to at least 10″, and grows for a deep pack. Gridlines white at 20%; the top one carries the unit ("60″"). Tick labels sit in a 48 px gutter right of the days, level with their gridlines, so they never cover the newest snow.
- Date labels under the chart, a week apart, counted back from the newest day, which is always labelled. Each is centred on its day. Four fit from 360 px up; the first days get none, so no label hangs off the edge.
- The chart is hidden from screen readers; a visually hidden table gives each day's depth, or "No reading".
- **States, one sentence each:** loading; the call failed; the station has no reading in 30 days, with no chart.

### Maps

**MEDI-811.** The area's Maps view: NOAA's snow on the Areas map's base map, with its card. Andy asked for the tab on 2026-12-31; the rest is Claude's choice. `docs/features/area-maps.md` has the words.

- **Over the map:** "Background" and one joined row of three 44 px choices (the elevation switch's look, the chosen one filled with the link colour), then "Show" and a 20 px checkbox with its name for each switch, in a 44 px target. One that is off for a reason goes quiet and struck through, with the reason in a sentence under it.
- **Map:** 440 px tall and edge to edge on a phone, 560 px on a wider screen. One finger scrolls the page.
- **Snow:** NOAA's own colours at 72%, over the shaded terrain and under the place names, in sharp 1 km squares. These colours are data, like the danger scale: they are used for nothing else. The zones aren't drawn with the snow, so only one set of colours is on the map.
- **Key:** right under the map, the 11 colours as one row at every width, as the map draws them, with the number each starts at in 14 px. A sentence says what no colour means. For Danger it is the Areas map's key.
- **Marks:** shapes tell them apart, never colour alone: this area is the larger dot with the link-colour ring, a station is a square with its name and depth, another saved area a dot, and a nearby place a smaller open dot.
- **Avalanches (MEDI-812):** the Areas map's dots, circles, key and card, with a time range beside the switch and no filters. Each dot has a ring outside its outline, 3 px of ground then 1.5 px of ink in the map's own tokens, so one of the two shows on every snow colour in both themes. A circle needs none: it is already ink with a ground edge.
- **One card at a time,** under the key: the area's own at first, then the pressed place's, station's or avalanche's.

### Snowpack this season

**MEDI-476.** The water in the snow this winter against normal and past winters, for US and Canadian points, full width under the nearby stations and places. `docs/features/season-snowpack-chart.md` has the words.

- **Near the top:** one line under "Right now", closed by a 1 px rule: "Snowpack is 124% of normal at Red Mountain Pass, 0.5 miles away." The first part links to the section. No line when there is no percent.
- Lead with the percent of normal at the large single reading size, then the water, the normal and the share of the usual peak in body text. One quiet note names the station, what its normal is made from, and that the figures are water, not depth.
- **The chart, 280 px tall (220 px on phones):** plain SVG in a box of the snow field colour, October 1 to September 30, from 0 to a round number above every season it can show, so choosing one never changes the scale. Gridlines white at 20%; the top one carries the unit. Tick labels sit in the 48 px gutter on the right.
- **Marks:** the lowest to the highest past season in range shading (white at 12%); the 10th to the 90th percentile in the same shading once more on top, so it reads stronger; the normal as a 2 px line in field quiet text, dashed (8 on, 5 off); this season as a 4 px white line, the thickest, ending in a 12 px dot at the latest reading; a compared season as a 2.5 px line in the band outer blue, dash and dot (12 on, 4 off, 2 on, 4 off). A day with no reading is a gap.
- Contrast over both shadings (light and dark): white 8.6 and 7.7 to 1, quiet text 5.8 and 5.2 to 1, blue 3.6 and 3.2 to 1. The shadings are 1.4 to 1 against the field and each other, so the key names them. No model colour is used, because this is no model's line, and no danger colour, because a low snowpack isn't a rating.
- Month names under the chart, each starting at its 1st; every other one on phones.
- **Compare a season:** a select above the chart, None at first, with the highest and lowest peaks on record labelled.
- **Reading a date:** a 2 px white marker moved by hover, drag, tap or the slider under the chart (the stake slider's look). The date and its readings sit above the chart, each beside a sample of its line. On phones the readings keep two rows, so the chart doesn't move. The marker follows the snow stake's rule for when it is drawn (MEDI-819, Andy's message of 2026-12-31), without a pin: when the pointer leaves and the keyboard isn't in the section's chart block, it fades out and the readings go back to the newest date. After a tap or a drag it stays until a tap outside that block.
- The drawing and its key are hidden from screen readers; the slider announces the date's reading, and a visually hidden table has a row for the 1st of each month.

### History

**MEDI-701.** How the danger and the listed problems changed, in the History view over "Forecast accuracy". Andy said on 2026-12-30 to build it without a review of its mock. `docs/features/area-history-section.md` has the words.

- **Head:** "History", then the area's name and elevation in a quiet note, then one joined row of three 44 px buttons: 7 days (the first shown), 30 days, Season. The elevation switch's look, the pressed one filled with the link colour.
- **The panel** is a box of the snow field colour, in both themes. Every strip has one column a day, oldest left, so all share one time axis. A later strip is one more row on the same columns.
- **Axis, on top,** in field quiet text: at 7 days each day's weekday and date, at 30 days the Mondays, for the season the start of each month. At 30 days and the season a label starts at a 1 px line at its day. One too near today ends at its line, and on phones it is left out.
- **Danger:** three rows, Alpine, Treeline and Below treeline, each day 28 px tall in its danger colour with its number in 14 px bold where the day is 26 px wide or more. Extreme is black with a 2 px white line above and under it. Days are 2 px apart, and touch in a season.
- **No forecast saved, or no rating:** a 1 px outline, white at 45% over the field (4.4 and 4.3 to 1), never a colour. In a season, such days in a row share one outline.
- **Problems:** one row for each problem listed in the range, by the first day it was. A 14 px bar on each day it was listed, whiter with its likelihood: white at 48% for Possible, 72% for Likely, full for Very likely and Almost certain, 36% for Unlikely. An outline when the center gave no likelihood. No danger colour.
- **Row names** are in a 152 px column left of the days, and above them on phones. Nothing scrolls sideways: a season's days get thinner.
- **Legend, at the foot of the panel,** because white bars can't show on the light page: the five levels with number and word, the outline, and the likelihoods in words.
- **Under the panel,** a quiet line names the center with a link.

### Small screens and credit

- Nothing scrolls sideways: charts take the column width. One exception: the hourly charts on a phone, because Andy asked for it on 2026-12-31 ("I also need a way on mobile to scroll the charts horizontally", MEDI-916; see Rows). The page itself never does. If labels do not fit, show fewer of them, never smaller ones.
- At 360 px, the same models show as on a wide screen, their readings four to a row.
- Attribution: "Weather data by Open-Meteo.com", linked to Open-Meteo, with "CC BY 4.0" linked to the licence, sits once in the page footer. It is not repeated on each chart.
- Charts are plain SVG. Every chart has its values in text (see Accessibility).

## Components

Source: Overmorrow for the plain navigation and controls; the avalanche danger scale for the danger block.

Reuse the existing components before adding one; a new one joins the shared set. Buttons, inputs, lists and dialogs look and behave the same everywhere.

**Navigation**

- Two items, both pages: Forecast and Areas. They are the same on every page (MEDI-431). The top bar and phone bottom bar hold page links only.
- Jumps within a forecast sit in an "On this page" row under the area header: small plain text links (Snow, Avalanche, Hourly, Discussion, Stations, Snowpack, Accuracy, Sources), only for sections the page has, in page order. No pill, tab or current mark. It is not pinned; on a phone it is one line that scrolls inside itself. Section headings keep a scroll margin so a jump lands below the pinned date band.
- The header on signed-in pages, in order (MEDI-310): the Medi wordmark, which opens Areas (signed out, the marketing page); the search box, "Search a peak, pass, town or ski area"; "Use my location"; then the page links. The area name and time sit on a line of their own under them.
- Signed out, only two pages show: the public marketing page at `/welcome` (MEDI-592), with a top bar and footer of its own, and sign-in. Sign-in has no page links (MEDI-413) and no top bar: one column, at most 352 px wide, centred on the screen, with the plate, the heading, one sentence and the button.
- Desktop: a 64 px top bar on the ground colour. The current item has a 2 px ink underline. At 1000 px and narrower the search box takes the bar's full width under the name.
- Phone: a bottom bar on the raised colour with a 1 px rule on top, each item an icon above its label.
- The theme switch (light, dark) sits in the footer, under every signed-in page (MEDI-290). Signed-out pages, such as sign-in, have no switch and no footer bar (MEDI-483); they still follow the saved or system theme. Beside it, drawn the same way, is the units switch: "Inches" and "Metric", 44 px tall, the one in use pressed (MEDI-901). A press shows at once and changes the page's numbers in place. When it doesn't save, the switch goes back and one sentence, in the footer's text colour, says so on a line of its own under the rest. At 360 px the two switches share the first line. After them is "Connect Claude", a text link in the footer link colour, 44 px tall, to the page of the same name (MEDI-831, Andy: "Own page, linked in the footer").

**Search box (MEDI-310)**

- An input with the shared field look, at most 448 px wide on one line with the links. Its list of places opens under it on the raised colour with a 1 px rule and the 6 px radius, no shadow.
- Each place is a row at least 44 px tall: the name in weight 700, then its kind and region in quiet 14 px text. The highlighted row is filled in the link colour with its text in the colour on it.
- Medi's official places come first under "Medi places", then the rest under "Other map results" (MEDI-844): each heading in quiet 14 px text at weight 700 on the rows' left edge, with a 1 px rule between the groups. Map results alone have no heading. When only Medi's places could be searched, one plain sentence stands under "Other map results". On the results page both are level 2 headings.
- No places, a failed search and the rate limit each show one plain sentence in the list's place, using the shared state message.
- "Use my location" is a control drawn like the theme switch's buttons: ground colour, 1 px rule border, ink text.

- **First area, any other place (MEDI-666):** while a user has no saved areas, the same box sits in the Areas page's body above the map, with a visible label over it and its list under it, for a place that isn't on the list below. The header has no search box then, so there is one place to type (MEDI-723).

**First area (MEDI-845)**

- While a user has no saved areas, the Areas page asks "Where do you ride?" and shows Medi's official places: a filter with a visible label, the list, the map, and one quiet button-shaped link to the search for any other place. Above 1000 px the list and the map are two equal columns with the link under the list; at 1000 px and narrower everything stacks in that order.
- The list is flat on the ground. A state or province is a native disclosure at least 44 px tall, its name at row heading size with its count in quiet text and a 1 px rule between two. A mountain range is a quiet 14 px heading. A place is a row at least 44 px tall: its name in weight 700, then its kind and elevation in quiet 14 px text.
- On a phone the states start closed. Above 700 px they start open and the list scrolls in its own 440 px box, each state's name pinned to its top.
- On the map each place is the smaller open dot of Maps.

**Save bar (MEDI-666)**

- On a phone, the forecast of a place that isn't saved has a bar fixed just above the bottom navigation: one full-width "Save this area" button with one quiet line under it. The raised colour with a 1 px rule on top, no shadow. It replaces the button under the heading at that width and goes once the area is saved.

**Controls**

- "Read the full forecast", "Read the full discussion" and "Show all reports" are native disclosures (`<details>`), drawn as controls, so they open without JavaScript.
- At least 44 px tall, with a 6 px corner radius and a 1 px border in the rule colour.
- Focus: a 2 px ring in the link and focus colour (white on the field), 2 px outside the control (Medi's choice).

**Danger block**

- Sits in "Avalanche danger", under the header, beside "Next storm". The center and zone are one quiet line under the heading.
- A 150 by 126 px mountain (124 px wide on phones), cut into three elevation bands, each filled with its danger colour.
- Beside it, three rows, one per band, top band first. Each row shows the level number and word, such as "4 High", in weight 800, with the band name under it. The text is in ink on the ground, not on a coloured chip.
- The center's own band names are used as published.
- Two days side by side, the forecast's first day and the next, stacked at 700 px and narrower. Each has its own mountain and rows, headed with the day and date, such as "Today, Tue Dec 29" (MEDI-281). In a narrow column the rows sit under the mountain. One day only when the center rates one; any later day is one line in words.

**Avalanche center quote**

- Stands in quotation marks, at the quote size. No coloured bar at the side.
- Under "What the avalanche center says". When the center sends a longer discussion, it follows in full at body size behind "Read the full forecast", which opens it in place with no navigation. Notes on a problem sit there too, each under the problem's name (MEDI-290).

**Forecast discussion**

- The forecast office that wrote it is one line under the heading at row heading size, such as "NWS Grand Junction", or its code, "NWS GJT", when the name isn't known (MEDI-882).
- Every section the office wrote, in order and word for word, under its own heading with its period and issue time. Never cut it.
- The key messages show first, or the first section when there are none. Every other section is under "Read the full discussion", which starts open and closes in place, with no navigation (MEDI-757, MEDI-290, replacing the earlier rule that nothing hides behind a button).

**Avalanche problem**

- Problem rows sit in "Avalanche danger", under the danger blocks (MEDI-290).
- An aspect and elevation rose: eight compass directions around three rings, with above treeline at the centre and below treeline on the outside. Affected parts are filled in the link colour; the rest are outlined in the rule colour.
- Each problem is a row: the rose, then the problem name, where it is in words, and two five-step bars (MEDI-281). Likelihood runs Unlikely, Possible, Likely, Very likely, Certain; size runs 1 to 5. The steps the center names are filled, a range fills every step in it, and the center's words show under each bar ("Possible", "1 to 2"). Filled steps use the link colour, empty ones an outline in the rule colour: never a danger colour. Each bar has a text alternative, such as "Likelihood: possible".
- "Recent reports nearby" (MEDI-693, MEDI-764) uses the same rose for what was reported, with its counts in words beside it, and the joined row of buttons for 7 or 30 days.
- A problem with no likelihood or size has no bar. One sentence under the problems explains the rose's rings.

**Snow by model table**

- Every model by day, in inches, in alphabetical order by name with the Average row last (MEDI-868). A dash when the model's run ended before the day did.
- The note above it names the quiet number under each model's snow, "Water (rain and melted snow)", and why it is smaller. There is no snow type column: it doesn't fit at 360 px.
- **Totals (MEDI-358):** under the table, its days added up. "Raw total" is the main figure: snow to one decimal at the large single reading size, "Water (rain and melted snow)" to two decimals in body text under it. When a snow station gives the models a factor, "Adjusted for terrain" sits beside it, or under it when the two don't fit, with its snow at the reading size (17 px, 700) and one quiet line naming the factor and the station: "× 0.82, from Red Mountain Pass". The adjusted figure is always set smaller than the raw one and never shown without it. With no factor, one quiet sentence: "No terrain adjustment is available here."

**Snow type word (MEDI-426)**

- One word for the snow: Wet, Dense, Average, Light or Very light, or "Rain and snow" or "Rain" when rain falls. It sits under the snow bar on a day card, and after "Snow type:" above the storm's detail sentence.
- Plain text in ink with a dotted underline, the only sign that it can be pressed. Its target is at least 44 px both ways. No colour of its own.
- Pressing, focusing or hovering it shows its numbers in one line: "0.8″ of water at about 14 to 1 makes 11″ of snow". The line opens under the word on the raised colour with a 1 px rule and the 6 px radius, no shadow, 14 px, over what follows, never wider than its card or column. Escape, moving on or a press elsewhere closes it.
- The same line is the word's accessible description.

**Areas table (MEDI-637)**

- **Snow:** the models' average in bold, then "likely 4–8″" and "Models split" in quiet text. The 7-day bar is the likely range in the link colour on a rule-coloured track, on one scale for every row. The 14-day cell has "3 models" in quiet text under its range (MEDI-766). In metric the range may go under "likely", and on a phone "cm" under its numbers, which stay whole (MEDI-899).
- **Danger:** a numbered chip in the danger colour beside the word, a line each for today and tomorrow, which never wraps. Under today's, when its forecast has ended, "From the forecast that ended at 4:30 PM" in quiet text, which wraps (MEDI-885). A 6 px band in the higher day's colour runs down the row's leading edge, only on a row that also has a number and word. In dark, Extreme's chip and band both have its outline.
- **Good snow:** a tag filled with the link colour, never a danger colour, with its reason beside it. Never at High or Extreme danger.
- **Custom (MEDI-847):** an area on a place of the user's own has a "Custom" tag after its name, here and beside the area page's heading: quiet 14 px text, weight 600, in a 1 px rule outline with the 6 px radius and no fill. An area on an official place has no mark.
- **Weather and wind (MEDI-641):** as snow: the main number in bold ("21° / 9°", "gusts 32 mph W, 2 PM"), its likely range under it in quiet text. The sky word is above the temperatures and the average wind last, in quiet text. No danger colours.
- **Column buttons (MEDI-641):** Snow, Safety, Weather, Wind and Snowpack in one joined row, the chosen one filled with the link colour. On a phone they share the width at 14 px.
- **Other elevations:** a text button in the link colour, at least 44 px tall, opens a table row for each, indented under the area. A column that doesn't vary by elevation says "same" in quiet text; one the API works out only for the main row has a dash.
- **Narrow:** in a table of 1040 px and narrower the danger sits under the area's name, or in its own column with Safety chosen. At 728 px and narrower the area spans the row, with its numbers in columns under it.

**Data age and Refresh (MEDI-647)**

- One line under the page's heading on Areas, and on a forecast page whose forecast didn't load ("Tried 6:55 AM"): "Updated 6:55 AM" in quiet text, in the viewer's time zone, with a quiet button, Refresh, at least 44 px tall, beside it. It wraps at 360 px. While the data loads the button reads "Refreshing…" and is dimmed; the page behind it stays. A reason not to refresh is one sentence under the line.

**Install note (MEDI-648)**

- For a signed-in person on a phone browser (a touch screen 700 px wide or narrower) who isn't in the installed app. No modal, banner over content or pop-up.
- On Areas only, as the last thing in the page's content, after the saved areas and before the footer, so a phone's first screen has the table (MEDI-752). With Map chosen, no saved areas or a list that didn't load, it is still last. In the page flow under a 1 px rule that separates it from what is above, never fixed, sticky or overlaid: the heading "Put Medi on your home screen" at row heading size, one quiet line, the steps for the phone, and a quiet Dismiss button at least 44 px tall. Once dismissed it never returns by itself, and focus goes to the page's heading without scrolling to it.
- The steps are one sentence, with the iPhone's Share icon drawn inline after the word "Share". Where Android Chrome offers its own prompt, an "Install Medi" button replaces the sentence.
- The permanent way back is "Install Medi on this phone" in the footer after the two switches, on phones only: a native disclosure, at least 44 px tall, that takes a line of its own when open. It moves to the Notifications page when there is one.

**Kept page with no connection (MEDI-651)**

- The installed app's last copy of Areas or a forecast. One line above the header, in ink at bold weight over a 1 px rule, no icon and no colour of its own: "No connection. Showing the forecast loaded Tue 6:55 PM." with a "Try again" link at least 44 px tall. "Slow connection." when Medi didn't answer in 5 seconds. From the 6th day on the time has its date; on a later day the line adds "“Today” on it is Tue, Dec 29."
- What needs Medi is left out: search, Refresh, Manage, the elevation switch, the map and the footer's controls. The charts stand still. The Areas table's column buttons work.
- Past the avalanche forecast's valid time the rules under States apply: the "No new avalanche forecast since" sentence in quiet text, no rating, no colour, no AI summary.
- A page with no copy is Medi's own "No connection" page: one sentence, a link to the kept Areas page if there is one, and "Try again".

**Sources**

- **Freshness line (MEDI-756, Medi's choice of words and limits):** one form for every source's time on the area page: what it is, its date and time with the area's time zone, then its age in brackets. Always a date, never a time alone. Quiet text while fresh; in ink and starting with "Old:" past the source's limit, so colour is never the only cue. The avalanche forecast's line also says which day it is for: "Avalanche forecast for today, issued …" (MEDI-781). The limits are in `apps/web/app/forecast/freshness.ts`.
- Each quoted block shows the source's name, when it was issued or when it expires, and a link to the original page. The link is for checking the text, not for finishing it: the full text is on the page.

## States

- Every screen that loads data has a loading, empty and error state, each with one plain sentence.
- When an avalanche forecast has expired or has not been published, say so in one sentence and show no danger colour. For an expired one the sentence is "No new avalanche forecast since Mon, Dec 28" (the day the center published the last one), never the word "expired", which reads as if Medi were broken. The area page, the Areas table and the email use the same words (`lib/no-new-forecast.ts`, `avalanche.NoNewForecast`).
- Destructive actions ask for confirmation or can be undone.

## Accessibility

- WCAG 2.2 AA: text contrast at least 4.5:1, every control usable by keyboard, a visible focus ring.
- **Touch targets (MEDI-650):** interactive controls are at least 44 x 44 px on touch screens. One drawn smaller, such as a word, a stand-alone link or a map marker, keeps its look and gets a larger invisible target. A link inside a sentence may stay text-sized; one that is a line or a sentence of its own, such as "Original forecast", may not. Where two markers' targets overlap on a map, the one nearer the touch wins, except that a saved area wins over an official place (MEDI-847).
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
