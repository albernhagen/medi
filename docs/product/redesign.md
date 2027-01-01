# Redesign: places, comparison and a decision-first forecast

The plan every redesign ticket builds from. Andy reviewed the mock and said to build it on 2026-12-29. Where a ticket and this file disagree, the ticket wins and the PR updates this file. `design.md` still sets type, colour and components; this file sets what each screen holds and in what order.

## Decisions

| Question                       | Answer                                                                                                                               |
| ------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------ |
| Forecast page order            | Danger and the storm headline first, then 14 days by day, the forecasters' words, hourly charts, reference tables                    |
| Map                            | A real pannable map. The browser may load map tiles from named tile hosts. It still calls no other outside service                   |
| Search suggestions as you type | Photon, the free OpenStreetMap search service, called by Medi's API. Nominatim's usage policy bars as-you-type search                |
| Chances                        | One chart: the likely range behind, model lines on top (MEDI-654)                                                                    |
| Email map                      | A link to the Areas map. No map picture yet                                                                                          |
| Forecast length                | 14 days, as a day-by-day strip and as hourly charts showing 3, 7 or 14 days                                                          |
| Snow stations                  | Nearby SNOTEL stations (the US government's automated mountain snow sensors) with depth, new snow, water content and air temperature |

## Views of the area page (2026-12-30, 2026-12-31)

Andy asked for a sub nav and a less overwhelming area page. The next day Andy asked for the weather office's discussion and Chris Tomer on their own tabs, and a new name for Weather. It is now eight views: Overview, Charts, Avalanche, Discussion, Tomer, Snowpack, Maps and History (MEDI-706, MEDI-707, MEDI-757, MEDI-811). This replaces the "Forecast page order" row above and the order under [Forecast page](#forecast-page). The header, the sub nav and each view's order are in the Layout section of [design.md](../../design.md#layout). The History view starts with the danger and the listed problems of the last 7 days, 30 days or the season (MEDI-701). Its later strips (snow, temperature, wind) go in the same panel, on the same days.

## Rules for every screen

- A place is found by name or on the map. No screen asks for a latitude and longitude. A pasted pair still works in the search box.
- A saved area always shows under the name its owner gave it. The geocoded address is one quiet line.
- Danger colours are only for avalanche danger ratings, including zones on a map. Snow amounts and chances use the link blue or white on the snow field.
- A range across models is written lowest to highest, "6 to 11 in" in sentences and "6–11" in tables.
- Every day or chart that not all models reach says how many models back it. A model's line ends with a label where its data ends. It never drops to zero.
- A map never asks for a forecast while it pans, or for each marker. A forecast loads when a place is opened.
- Chances stay off the Areas table. They cost about five times a forecast in Open-Meteo calls.
- **Days 8 to 14 show snow like days 1 to 7 (MEDI-619).** Andy decided on 2026-12-30: "Not worried about 7+ days being uncertain, i think that's understood." Each day card shows the models' snow range, and each model's snow total line and snowfall bars run as far as that model does, with no "less certain" styling or wording. This replaced the rule from MEDI-342 that model snow stops at day 7. The chance bands and the chance of snow by day also cover all 14 days. A storm headline that reaches past day 7 is still a low-to-high range, and the daily email shows no day past day 7, only a 14-day snow total (MEDI-767). See `docs/features/long-range-chances.md`.
- Charts stay plain SVG with no chart library. The map is the one place a library is used.
- Each piece works at 360 px wide with no sideways page scroll, in light and dark.

## Header, on every page

1. Medi, which links to Areas.
2. A search box: "Search a peak, pass, town or ski area". Results list the name, what and where it is, its elevation, and its avalanche center with today's danger. Choosing one opens its forecast.
3. "Use my location".
4. Areas and Forecast links. On a phone these stay in the bottom bar.

The Light and Dark switch moves to the footer. A signed-in visit to `/` opens Areas.

## Areas page

Top to bottom:

1. Heading, the fetch time and the count of areas.
2. One sentence naming where the most snow falls this week and any avalanche warning.
3. The map and the comparison table, side by side above 1000 px, map first from 701 to 1000 px. On a phone, one at a time behind a List and Map switch, List first (MEDI-649).

**Map.** Avalanche zones shaded by today's highest danger, with the five-level key under it. A pin for each saved area, labelled with its name and 7-day snow. Choosing a pin marks its row, and choosing a row marks its pin. A click elsewhere drops a pin that shows the name, elevation and zone, with Open and Save (see [Adding a place](#adding-a-place)).

**Table.** One row per area. Any column sorts. The default is by name, A to Z.

| Column    | Holds                                                                                                                                                                                                                                         |
| --------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Area      | Saved name as a link, the forecast elevation with its name, avalanche center, "Avalanche warning" when one is in effect, a rain or thaw note, a blue "Good snow" tag with its reason, and a button for the area's other elevations (MEDI-637) |
| Danger    | Today and tomorrow, each a numbered chip in the danger colour and the word, then the problems. A colour band on the row's edge has the higher of the two                                                                                      |
| Last 24 h | New snow measured at the nearest SNOTEL station, or a dash where there is none                                                                                                                                                                |
| Snowpack  | Percent of normal, the snow water, then the station and its distance; "Too early to compare" or a dash                                                                                                                                        |
| Next 24 h | The models' average snow, the likely range (25% to 75%) under it, "Models split" when they are far apart                                                                                                                                      |
| 3 days    | The same                                                                                                                                                                                                                                      |
| 7 days    | The same, with a bar of the likely range on one scale for every row                                                                                                                                                                           |
| 14 days   | The same to the end of the forecast's 14th day, with how many models reach that far, "3 models"; a dash under 2 (MEDI-766)                                                                                                                    |
| Weather   | Today, tomorrow and the day after: the sky word, the average high and low, the high's likely range. Then today's daytime freezing level with its likely range (MEDI-641)                                                                      |
| Wind      | The same three days: the average peak gust with its direction and hour, its likely range, the average wind (MEDI-641)                                                                                                                         |

Five buttons at every width choose one group of columns at a time beside Area: Snow, Safety (the danger), Weather, Wind and Snowpack (MEDI-641). In a table of 1040 px or narrower, which includes the space beside the map on most laptops, the danger is under the area's name unless Safety is chosen. A wider one keeps the Danger column beside every group and shows Snowpack with Snow. On a phone each row stacks, the area above its numbers. Rename and Delete move off the row into the area's own page.

## Forecast page

Top to bottom:

1. **Header.** Saved name, or the place name for an unsaved point. One quiet line: elevation, avalanche center and zone, address. Fetch time. Save, or Rename and Delete.
2. **Right now.** One line from the current hour: temperature, feels-like, wind and gusts, sky, and the nearest station's depth and 24-hour new snow. Under it, one more line: "Snowpack is 124% of normal at Red Mountain Pass, 0.5 miles away.", linked to the season's chart (MEDI-476).
3. **Warnings**, when there are any.
4. **Avalanche danger** and **Next storm**, side by side above 1000 px.
   - Danger: today and tomorrow as two pyramids, each headed with its day and date. Then each avalanche problem as a row: an aspect and elevation rose, a five-step likelihood bar from Unlikely to Certain, a five-step size bar from 1 to 5, the name and where it is. A range fills a span of steps.
   - Next storm: the storm headline, a supporting sentence on snow level, wind and temperature, a line on what comes before and after, then the AI summary.
5. **14 days, day by day.** A card per day: weekday and date, snow range with a bar, sky, high and low, peak gust, and "N of M models". Choosing a day moves the hourly charts to it.
6. **What the avalanche center says** and **What the weather office says.** The bottom line and the key messages show. "Read the full forecast" and "Read the full discussion" open the rest in place.
7. **Hour by hour**, on the snow field. See below.
8. **Snow by model** table, then **Nearby stations and places**: a small map of the point, its zone, SNOTEL stations and nearby named places, a station table, and nearby places with Save.
9. **Snowpack this season** (MEDI-476). Percent of normal, then the season's chart from October 1 to September 30: this winter's water in the snow against the normal, over the range of past winters, with a past season to compare. For US and Canadian points. See `docs/features/season-snowpack-chart.md`.
10. Sources.

**Storm headline.** A storm is a run of hours in which most models have snow. The headline gives its total as a range, when it starts and ends, and its heaviest period: "6 to 11 in from Friday evening to Sunday morning, heaviest Saturday afternoon." With no storm in 14 days it says so and gives the next chance. It says models disagree only when their water differs, not their snow ratio.

**Hour by hour.** In this order:

1. A choice of 3, 7 or 14 days. A phone opens on 3.
2. The model key. One chip per model, grouped as Blend, Conventional and AI. A chip shows the line's colour and dash and the model's snow total at the stake. Pressing it hides or shows the line. Its info button opens a card: name, kind, grid size, how far it runs, one or two sentences on what it is good at.
3. Where the likely range comes from, in one line. It always shows, with no checkboxes. Its key, a "How to read this" and the choice of model family sit by the first chart that draws it (MEDI-654, which replaced two checkboxes here).
4. The stake's date and hour, its slider, and a band of days with dates. This block sticks to the top of the screen while the charts scroll.
5. Chance of 1, 6 and 12 inches for each day, as a number over a small bar.
6. Chart groups that open and close. Each header shows the reading at the stake when closed. Open at first: Snow total, Snowfall per 6 hours, Temperature, Freezing level, Wind gusts, Sky (closed at first until MEDI-621). The choice is remembered on the device.

Every chart has darker columns for night, a line at each midnight, a dotted line at the current hour and the stake line.

| Chart                | Draws                                                                                                 |
| -------------------- | ----------------------------------------------------------------------------------------------------- |
| Snow total           | The likely range, a line per model, an "ends" label where a model stops                               |
| Snowfall per 6 hours | A pale bar to the highest model and a bright bar to the lowest. Reading adds water and the snow ratio |
| Temperature          | A line per model, feels-like as a dotted line, a dashed line at 32°F                                  |
| Freezing level       | A line per model that has it, a dashed line at the point's elevation                                  |
| Wind gusts           | A gust line per model that has gusts, the wind speed as one thick line, direction at the stake        |
| Sky                  | Three rows of cells for cloud at high, middle and low levels                                          |

AI models use the colour of the model they learn from, with a dashed line. Past about day 5 the models step every 3 to 6 hours, and a note under the key says later days read as blocks.

**Water and the snow math.** Andy asked on 2026-12-29 to see the water in the forecast and how Medi turns it into snow (MEDI-327).

- The Snow by model table shows each model's water, rain included, in inches to two decimals, beside its snow for the same hours, with a median row. A model with no water for an hour shows a dash, never 0.
- The stake's reading on the snow chart adds the hour's water and snow ratio: "This hour's snow, average of the models: 3.0″. Water in it: 0.21″, at 14.4 to 1". When part of the water is rain the sum wouldn't add up, so it says "0.30″, part rain" instead.
- Since MEDI-426 one word says what kind of snow a day or storm brings, and water is always worded as what the snow is made from.
- "How snow is worked out" opens in place under the table: snow = water × snow ratio; colder snow is lighter, so its ratio is higher; where the ratio for the hours shown came from (NBM's own or temperature) and its range; that NBM's snow is NBM's own; and that water includes rain.
- All of its words live in one file, `apps/web/app/forecast/snow-math.ts`, driven by the API's `hourly.snowRatio` and `hourly.snowRatioSource`. A change to the method needs only that file and the API.

**Station table.** Up to three SNOTEL stations within 15 miles, nearest first: name, elevation, distance, depth, new snow over 24 hours, 3 days and 7 days, water content and air temperature. Each opens its 30-day depth chart.

## Elevations

Andy, 2026-12-29: "i'm curious at the pass but i'm also curious 1500ft up to where I'd skin to go ski." A saved area follows up to three elevations of its place, the place's own first (MEDI-348, MEDI-350). See `docs/features/forecast-elevations.md`.

- **By elevation (MEDI-653).** First in Charts: the elevations side by side, highest first, with snow, snow type, temperatures, one wind and the freezing level in words. "★ Default" marks the default and "Make default" moves it. It replaces the header's segments.
- **One switch.** A button per elevation moves every chart, Right now and the day cards: pinned over the charts in Charts, in the header elsewhere. The default elevation opens first. The choice is in the address (`&elevation=12500`). An area with one elevation shows no switch. "Edit elevations" is in Manage: up to three rows of a label and feet, the first fixed at the place's own feet.
- **What moves.** Right now, the storm headline, the 14 days, hour by hour with its chances, and the snow by model table are worked out at the chosen elevation from the place's own forecast, with no Open-Meteo call. The avalanche danger, the forecasters' words and the stations stay the place's. The danger drawing marks the chosen elevation's band only when the center gives band elevations; none does yet, so it marks nothing.
- **The note.** While another elevation is shown, a quiet line under the header's switch (in Charts, "How to read this") says it was worked out from the forecast at the place's own elevation, that temperature and the rain or snow line follow the height, and that water and wind are the same at every elevation.
- **Areas table.** For an area with more than one elevation, the row shows its default elevation (its own until the user picks another, MEDI-652), and "N more elevations" under the name opens a table row for each other one (MEDI-637). The glance works them out from the stored forecast: no Open-Meteo call.
- **Daily email.** Each area's default elevation (MEDI-652).

## Adding a place

Andy, 2026-12-29: "Maybe there should be some onboarding for a location to pick nearby points (or ski resorts, also important!) and to also pick/suggest different elevations (maybe up to 3)." Since MEDI-664 every Save opens one screen, "Save this area". See `docs/features/add-a-place.md`.

1. **Name.** One field, filled in with the place's name.
2. **Forecast for.** Only for a point pressed on a map with a place already on Medi 0.1 to 1 mile away: that place, chosen first, or the pin, each with its elevation. In every other case Medi decides.
3. **Elevations to forecast.** The place's own, fixed, and a ticked checkbox for 1,500 ft higher. Labels and a third elevation are in Edit elevations on the area's page.

- **Look.** On the raised colour with a 1 px rule and the 6 px radius, no shadow. At the foot of a phone's screen; 560 px wide in the middle of a wider one. The page behind is dimmed with black at 50%. No danger colours.
- **Buttons.** Cancel and Save area, always in view under the fields. They wrap when they don't fit.
- **After Save area** the sheet says the area is saved and lists the nearby ski areas, passes and peaks, each with an Add that saves it at once (MEDI-665). Done opens the first area's forecast page. A part whose data doesn't load is left out, and Save area still works.

## Daily email

1. A table with a row per area, by name from A to Z: danger today and tomorrow, average snow with its likely range for the next 24 hours, 3 days and 7 days, average 14-day snow, today's wind and peak gust in one line, any warning, and a rain, thaw or good-snow note when there is one. On a phone each area is a stacked block, without the ranges (MEDI-767).
2. A short block per area: bottom line, problems with likelihood and size, three days of weather, and a link into Medi.
3. A link to the Areas map.
4. The full avalanche forecast and discussion text for each area, at the end.

## Build order

1. Read the page faster: saved name as title, page order, time axis, avalanche problem charts.
2. After the data tickets for snow ratio, models and ensembles: storm headline, model key, chances in one chart, 14-day strip, added charts, the "right now" line.
3. Places: search, the Areas table, the maps, stations.
4. Email.
