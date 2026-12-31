# Light: Bluebird, Mixed sun, Flat light, Socked in

One word on the forecast page says whether you will see the sun or ride in the cloud (MEDI-661). It is on every day card on Overview, and hour by hour in a thin strip under the weather symbols in the Weather view. Andy asked for one field "that lets me know if I'm playing in a bluebird day, flat light, or truly socked in".

It uses only data the page already has: no new Open-Meteo call or variable. One in, one out: it adds no screen, link, setting, store or endpoint, so nothing goes.

## The rule

The first word that fits, in this order:

1. **Socked in:** in at least half the daytime hours, low cloud is 80% or more, with visibility under 1 mile or humidity of 95% or more.
2. **Flat light:** total cloud is 70% or more, or snow or rain falls in at least half the daytime hours, or middle plus low cloud is 60% or more (the two daytime means added up).
3. **Bluebird:** total cloud is under 20%, and no daytime hour has snow or rain.
4. **Mixed sun:** everything else.

An hour's word uses the same tests on that hour alone.

- **Daytime** is from sunrise to sunset, or 6 AM to 6 PM local on a date missing either one. An hour counts by the time it starts.
- **Total cloud** is the mean of the models' daytime means, from every model but AIGFS. A model with a gap in the daytime is left out of that day. The mean is rounded to the whole percent the card shows before it is compared, so "70% cloud" is always Flat light or Socked in.
- **Snow or rain** falls in an hour when the weather symbols say so: more than half the models have 0.05″ of snow or more, or the middle model has 0.01″ of rain or more.
- Low cloud, middle cloud, visibility and humidity are the point's own values. Without them there is still a word, from the other tests. When only some hours are missing:
  - **Socked in:** an hour without the values it needs counts as not socked in. The day is still Socked in when at least half of all its daytime hours are known to be.
  - **Middle plus low cloud:** a gap in either one skips this test for the day.
- With no cloud data from any model, there is no word.

## On the day cards

Under the sky word: "Flat light, 80% cloud". "models split" follows when the highest and lowest model's daytime cloud differ by 40 points or more. A day with no cloud data has no line, and its card keeps the line's room. The room is that of the longest text: two lines on a wide screen, and one line across the whole row at 700 px and narrower.

The sky word keeps its own rule, from the weather codes. The two can differ: "Snow" and "Socked in" are both true of one day.

## In the hourly charts

- The strip sits right under the weather symbols, in the row called "Weather and light". It is always 16 px tall: a 4 px gap, then 12 px cells.
- It has one cell for each weather symbol, over 3, 6, 12 or 24 hours. A cell takes the most common light of its daytime hours, the worse one on a tie.
- A cell with no daytime hours has only the night tint. A daytime cell with no data is bare.
- The colours run from pale blue (Bluebird) to dark blue (Socked in), and Socked in is hatched too. The key with the four words is beside the row.
- The readout says the light at the chosen time: "Light: Flat light", "Light: night", or a dash with no data. It is the hour's own light, so it can differ from the cell's.
- Screen readers skip the drawing and get a list of each day shown with its daytime light.
- "What the light words mean", closed under the charts, has one line per word.

## Architecture

- `apps/web/app/forecast/light.ts` (no React, no clock) holds the cut points as named constants, and the rule. `lightOver` decides for any set of hours, so a day and an hour share it. `forecastLight` applies it to a forecast, and `lightCells` makes the strip's cells.
- `apps/web/app/forecast/light-strip.tsx` draws the strip, its key, the list for screen readers and the closed section. `charts.tsx` passes it the midnight, current-hour and stake lines.
- `apps/web/app/forecast/held.tsx` keeps the room for the longest text (MEDI-620). It moved out of `charts.tsx` so the day cards can use it.
- The API already sent each model's hourly `cloudCover`. `medi-api-client.ts` now keeps it as an optional field. A missing or unreadable list leaves out that model's cloud only.
- The page works the light out on the server and sends the charts one word per hour, not each model's cloud.
- Tests: `light.test.ts` (each side of every cut point, night, 12-hour and tied cells) and `light-page.test.tsx` (the cards, the strip, its colours, and that the forecast page passes it the light).
