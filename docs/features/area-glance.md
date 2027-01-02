# Today's conditions on the dashboard

Each row on `/areas` shows the area's snow, wind and avalanche danger, so a user can compare areas before opening one (MEDI-135; since MEDI-318 as a comparison table, [areas-dashboard.md](areas-dashboard.md)). One API route, `GET /areas/{id}/glance`, combines the weather and avalanche services for one saved area.

One in, one out: nothing is replaced. The rows gain one line, and the API gains one route.

The glance also carries the numbers the Areas page's comparison table and the email's overview table will show (MEDI-293, `docs/product/redesign.md`, "Areas page"): the area's elevation, snow ranges for the next 24 hours, 3, 7 and 14 days, the freezing level, danger by band for today and tomorrow with the forecast's problems, the nearest SNOTEL station, and the snowpack against normal (MEDI-475). The daily email's overview table shows each snow period's average and likely range (the 14-day average alone), today's wind and peak gust (MEDI-767), the danger for both days, the rain or thaw note and the good-snow label (MEDI-638, [daily digest](daily-digest.md)), from the same Go code, not through this route. The Areas page's table shows them (MEDI-318), with three days of weather and wind (MEDI-641). It never carries chances of snow: they cost about five times a forecast. MEDI-293 replaces the glance's small Open-Meteo request with the saved full forecast ([ADR-0132](../architecture/adr/0132-area-glance-reads-the-saved-forecast.md)).

## Product

The Areas page's table ([areas-dashboard.md](areas-dashboard.md)) shows the glance. What it keeps from the first version of the row (MEDI-135):

- **Warning:** when the center has an avalanche warning in effect, the row says "Avalanche warning" in bold under the area's name, with no danger colour. The text is on the forecast page. A US watch or special bulletin says "Avalanche watch" or "Special avalanche bulletin" instead (`bulletin` in the API is `watch` or `special`, left out otherwise; MEDI-165). A Canadian warning ends with its forecast; a US one has its own expiry time and can outlast it ([avalanche forecast](avalanche-forecast.md)).
- **Answers without a rating** are quiet text with no danger colour, each its own sentence: expired, off-season, no zone, no forecast today, no rating, early season, a summary with no rating, and "The avalanche forecast is on the center's site" for a center that publishes only on its own site (with "Whole zone: 2 Moderate" when avalanche.org's map has a rating). "No rating" and "early season" never become a level.
- **One part fails:** the other still shows: the weather cells say "Didn't load", or the danger cell says "The avalanche forecast didn't load." When the whole glance fails (the API is down), every cell of the row says "Didn't load". The other rows are not affected.
- **Daily limit:** when Open-Meteo's daily calls are used up and nothing recent is cached, the weather cells show a dash, and one sentence above the table says so for the whole page.
- **Loading:** each row streams in on its own, so a slow area doesn't hold up the table.
- **Snowpack** (MEDI-475): the table's Snowpack column. The rest of the row never waits longer or changes because of it (MEDI-816):
  - The source is slow or fails: the cell shows the last snowpack Medi saved for the area, while its reading is at most 3 days old. With none saved it says "Didn't load".
  - No station within 50 miles has a recent reading and a normal: it says "No station within 50 miles".
- **Recent slides** (MEDI-694): the avalanches reported near the area, in the table's Safety group ([areas dashboard](areas-dashboard.md)). When the API can't say, the cell says "Didn't load", not the dash that means none were reported.
- **Snow, danger and notes** (MEDI-636, MEDI-637): the table shows each snow period's average and likely range at every elevation, "Models split", the good-snow flag with its reason, the rain or thaw note and the row's danger. How each is worked out is under "API" below. The daily email's table shows the average, likely range, danger, note and good-snow label too (MEDI-638), and today's wind (MEDI-767), from the same Go code and not through this route.
- **Weather and wind for three days** (MEDI-640): the API sends today's, tomorrow's and the day after's temperature, sky, gust, wind and freezing level, each as the models' average and likely range. The table's Weather and Wind groups show them, with today's freezing level only (MEDI-641, [areas dashboard](areas-dashboard.md)). They replace the glance's old `peakGust`, `highF` and `lowF`.
- **A field is missing or malformed:** a snow window, or a day's weather or wind value, with no usable average is a dash; a likely range, tag, note or danger band is left out. The 14-day period is a dash too when its count of models is missing or malformed. The rest of the row still shows.

To check it: `docker compose up --build`, sign in, add two areas, open `/areas`. Each row fills in; open one area's forecast and back, and the dashboard reuses that forecast.

## API

`GET /areas/{id}/glance`, signed in, for the caller's own area. Another user's area, a missing one and an ID that can't be an area all answer 404 `not_found`; the store being down answers 503 `areas_unavailable`. Otherwise it is always 200 with `Cache-Control: no-store`:

```json
{
  "areaId": "q3Xk9TzP2mLwR8sVb1Yc",
  "elevationFeet": 10318,
  "weather": {
    "status": "ok",
    "date": "2026-12-26",
    "timeZone": "America/Denver",
    "fetchedAt": "2026-12-26T15:00:00Z",
    "snow": {
      "low": 0.5,
      "middle": 1.4,
      "high": 3.0,
      "average": 1.4,
      "likelyLow": 0.9,
      "likelyHigh": 2.1,
      "modelsSplit": false
    },
    "noSnow": false,
    "modelsDisagree": true,
    "gustMph": 34,
    "next24h": {
      "low": 1.0,
      "high": 3.0,
      "models": 7,
      "average": 1.9,
      "likelyLow": 1.4,
      "likelyHigh": 2.3,
      "modelsSplit": false
    },
    "next3d": {
      "low": 4.0,
      "high": 9.0,
      "models": 7,
      "average": 6.4,
      "likelyLow": 5.2,
      "likelyHigh": 7.6,
      "modelsSplit": true
    },
    "next7d": {
      "low": 6.0,
      "high": 14.0,
      "models": 5,
      "average": 9.8,
      "likelyLow": 8,
      "likelyHigh": 11.5,
      "modelsSplit": true
    },
    "next14d": {
      "low": 9.0,
      "high": 21.0,
      "models": 3,
      "average": 14.5,
      "likelyLow": 9,
      "likelyHigh": 21,
      "modelsSplit": false
    },
    "freezingToday": { "lowFt": 8200, "highFt": 10400, "models": 6 },
    "freezingTomorrow": { "lowFt": 6900, "highFt": 8100, "models": 6 },
    "days": [
      {
        "date": "2026-12-26",
        "high": { "average": 24.5, "likelyLow": 22, "likelyHigh": 27.5 },
        "low": { "average": 11.2, "likelyLow": 8, "likelyHigh": 13.5 },
        "sky": { "word": "Partly cloudy", "agree": 5, "models": 7 },
        "gust": {
          "average": 34,
          "likelyLow": 28,
          "likelyHigh": 41,
          "peaksAt": "2026-12-26T14:00:00-07:00",
          "windFromDeg": 270
        },
        "wind": { "average": 12, "likelyLow": 9, "likelyHigh": 15 },
        "freezing": { "average": 7400, "likelyLow": 6800, "likelyHigh": 8000 }
      }
    ]
  },
  "avalanche": {
    "status": "rated",
    "level": 3,
    "rating": "considerable",
    "day": "tomorrow",
    "date": "2026-12-27",
    "dayName": "Saturday",
    "center": "Colorado Avalanche Information Center",
    "centerShortName": "CAIC",
    "expiresAt": "2026-12-27T00:00:00Z",
    "warning": false,
    "forecastUrl": "https://avalanche.state.co.us/...",
    "today": { "above": 3, "near": 3, "below": 2 },
    "tomorrow": { "above": 3, "near": 2, "below": null },
    "problems": ["Persistent Slab", "Wind Slab"]
  },
  "station": {
    "name": "Mesa Lakes",
    "distanceMiles": 0.8,
    "date": "2026-12-26",
    "newSnow24hInches": 4,
    "depthInches": 48
  },
  "goodSnow": {
    "reason": "6″ of dry snow by Tuesday, light wind",
    "averageInches": 6.3,
    "lastDay": "Tuesday"
  },
  "thawNote": {
    "date": "2026-12-29",
    "precipitation": true,
    "text": "Rain possible Tue afternoon"
  },
  "rowDanger": 3,
  "recentAvalanches": {
    "count": 6,
    "largestSize": 2.5,
    "sources": [
      {
        "name": "Avalanche Canada Mountain Information Network",
        "url": "https://avalanche.ca/min"
      }
    ]
  },
  "elevations": [
    {
      "label": "Lake",
      "feet": 10318,
      "default": true,
      "next24h": { "low": 1, "high": 3, "models": 7 },
      "next3d": { "low": 4, "high": 9, "models": 7 },
      "next7d": { "low": 6, "high": 14, "models": 5 },
      "next14d": { "low": 9, "high": 21, "models": 3 }
    },
    {
      "label": "Ridge",
      "feet": 11800,
      "default": false,
      "next24h": { "low": 2, "high": 4, "models": 7 },
      "next3d": { "low": 5, "high": 11, "models": 7 },
      "next7d": { "low": 8, "high": 17, "models": 5 },
      "next14d": { "low": 12, "high": 26, "models": 3 }
    }
  ],
  "snowpack": {
    "percentOfNormal": 124,
    "percentReason": null,
    "waterInches": 11.8,
    "normalInches": 9.5,
    "percentOfPeak": 47,
    "date": "2026-12-29",
    "stationName": "Red Mountain Pass",
    "distanceMiles": 0.5,
    "source": {
      "name": "USDA NRCS SNOTEL",
      "url": "https://wcc.sc.egov.usda.gov/",
      "attribution": ""
    }
  },
  "snowpackStatus": "ok",
  "source": {
    "name": "Open-Meteo",
    "url": "https://open-meteo.com/",
    "licence": "CC BY 4.0",
    "licenceUrl": "..."
  }
}
```

- `weather.status` is `ok`, `daily_limit` (with `resetAt`), `not_covered` or `failed`. Only `ok` has values.
- `avalanche.issuedDate` is the day the center published the forecast, `YYYY-MM-DD` in the area's time zone (the forecast's own zone, else an offline lookup of the area's point); left out when unknown. For `expired` the table says "No new avalanche forecast since Mon, Dec 28." from it, and "No new avalanche forecast yet." without it.
- `avalanche.status` is `rated`, `no_rating`, `early_season`, `summary`, `expired`, `link_only`, `no_zone`, `off_season`, `no_forecast` or `failed`. Only `rated`, and `link_only` with the zone's map rating, have a `level`. `link_only` keeps the "whole zone" case: one `level` and no bands.
- `avalanche.expiresAt` is when the center says the forecast stops being valid; left out when unknown. The web portal reads it for the installed app's [kept pages](offline-pages.md), which drop the danger from then on.
- A value that can't be worked out is `null`, never 0: `elevationFeet` when the point can't be looked up; each window when no model covers it; `today` and `tomorrow` when the forecast has no such day or no ratings; a band with no rating (including early season); `station` when no SNOTEL station within 15 miles has a reading in the last 3 days, or SNOTEL fails; the station's `newSnow24hInches` and `depthInches` when it didn't measure them. `problems` is `[]` with none, or when the forecast covers neither today nor tomorrow; a US forecast issued in the evening for the next day has `today` as `null` and keeps its problems.
- There are no chances (probabilities) in the answer.
- `snowpack` (MEDI-475) is the summary of `GET /snow/season` ([snowpack against normal](snowpack-normals.md)) at the same station that route would pick: the nearest SNOTEL, British Columbia or Alberta station within 50 miles with a recent water reading and a normal. It comes from the summary call only (the recent-water call, cached 1 hour), never the station's full record. `percentOfNormal` is `null` with `percentReason` `too_early` when the normal is under 1 inch; `percentOfPeak` is `null` when the station has no usual peak. `source` credits the station's network, with the licence's statement in `attribution` for British Columbia and Alberta (empty for SNOTEL). It runs beside the other parts and never changes them.
- **When the snowpack is late or fails** (MEDI-816, [ADR-0311](../architecture/adr/0311-save-the-last-snowpack-summary.md)): the glance waits for it at most 4 seconds from the start of the request. Then it answers with the summary last saved for the area's point, while that reading is at most 3 days old by the station's calendar; `date` is the saved reading's own day. A late answer still fills the cache and is saved. Each new summary is saved in Firestore, so a newly started API has it.
- `snowpackStatus` says why `snowpack` is `null`: `no_station` when no station within 50 miles qualifies, `failed` when the source failed or was late and nothing recent enough is saved. It is `ok` with a snowpack, saved or live. The web shows a dash only when an older API sends neither.
- `average`, `likelyLow`, `likelyHigh` and `modelsSplit` (MEDI-636) are on every snow period: today (`weather.snow`, where `average` equals `middle`), the next 24 hours, 3, 7 and 14 days, and the same four windows in `elevations` (left out of the example there). The web no longer reads `low`, `high`, `freezingToday` or `freezingTomorrow`, and reads `models` only on `next14d` (MEDI-637, MEDI-766); the API still sends them.
- `next14d` (MEDI-766) is left out, not null, when fewer than 2 models reach day 14, in `weather` and in each of `elevations`.
- `weather.days` (MEDI-640) is today, tomorrow and the day after, in that order (the example shows one), at the area's default elevation. Temperatures are in °F, `gust` and `wind` in mph, `freezing` in feet above sea level. A value no model has is left out of its day, not null and never 0. `gust.peaksAt` is the start of the hour, local with its UTC offset; `gust.windFromDeg` is where the wind comes from, left out when no model has a direction or they cancel out. The whole list is left out unless `status` is `ok`.
- **Default elevation** (MEDI-652, [area elevations](area-elevations.md)): `weather`'s snow, the days' temperatures and sky, `goodSnow` and `thawNote` are for the area's default elevation, and exactly one entry of `elevations` has `default: true` to say which. It is the place's own when no default is set or the default is out of range for the point. Wind, gusts and freezing levels are the same at every elevation. `elevationFeet` stays the point's own.
- `goodSnow`, `thawNote` and `rowDanger` (MEDI-636) are left out, not null, when they don't apply. The example shows all three only to show their shape: an area with a thaw note never has `goodSnow`.
- `recentAvalanches` (MEDI-694) is how many avalanches were reported within 50 km in the last 7 days, with the largest destructive size (`null` when no report has one). It comes from Medi's stored reports alone and costs no outside request, even when they are out of date. CAIC's are never counted, whoever asks ([avalanche activity](avalanche-activity.md#counts-for-the-areas-page-and-the-email)). `sources` are to be credited. A `count` of 0 means none was reported. The whole field is `null` when nobody can say: the store failed or took over 4 seconds, or no source was read in the last 24 hours (ADR-0694).
- `elevations` (MEDI-350, [forecast elevations](forecast-elevations.md)) has the four snow windows at each elevation the area follows, the place's own first; the one marked `default` has the same numbers as `weather`. The others are worked out from the same full forecast with the forecast route's derived columns ([ADR-0161](../architecture/adr/0161-derived-elevation-forecast.md)), in the same request and with no Open-Meteo call. It is `[]` when the weather part has no numbers. An area whose own elevation is not known yet has one entry, the point's own.

### How today's snow and wind are worked out

- **Today** is the date in the area's time zone (the offline time zone lookup), the same zone the forecast page uses.
- **Each model's day** is added up from its hours with the code the full forecast uses for a day (`mapDailyForecast` in `apps/api/internal/weather/service.go`): the sum of the hourly snowfall and the strongest hourly gust. A model whose day is partial (values for only some hours) is left out, as on the forecast page. Open-Meteo's own `daily` sums are never asked for: on 2026-12-26 at Snoqualmie, `ecmwf_aifs025_single` gave 0.90 inches from the hours against 0.52 from `daily`.
- **Snow depth:** each model's hourly snowfall is worked out from its water with the same hourly snow ratio as the forecast page ([ADR-0109](../architecture/adr/0109-snow-depth-from-model-water-and-snow-ratio.md)), so the line and the page give the same snow for today. It is the same full forecast the page reads.
- **Across models:** only models in consensus count (AIGFS is out, ADR-0123). Today's snow is the lowest, the average (the `middle` field) and the highest of the models with the whole day (MEDI-334); the average, not the median, because precipitation is skewed. `gustMph` is the middle of those models' strongest gusts. AIFS has no gusts (its column is all nulls, unit `"undefined"`), and NBM has no values outside its area: both are normal and leave the model out, never 0.
- **Windows:** the next 24 hours, 3 days and 7 days start at the current hour in the area's time zone. A model counts in a window only when it has snowfall for every hour of it, so a model that stops after 4 days is in the 3-day range and out of the 7-day one. `models` is how many counted. A window the forecast doesn't reach at all is null.
- **14 days** (`next14d`, MEDI-766): from the current hour to the end of the saved forecast's 14th day, counting the day it starts on. That is 13 days and the rest of today, not 14 times 24 hours: the forecast is 14 calendar days long, and asking for a 15th would cost more Open-Meteo calls.
  - Only models with snowfall for every hour through day 14 count: today ECMWF, AIFS and GFS. The others stop between day 3.5 and day 11, and would drag the total down.
  - `models` is how many counted. With fewer than 2 the period is left out.
  - After midnight a forecast saved the evening before is still used, normally for up to 3 hours. The period then ends with that forecast's last day, one day sooner, instead of going missing.
- **Freezing level:** `freezingToday` and `freezingTomorrow` are for the whole calendar day in the area's time zone. Each model with a freezing level for every hour of the day gives its lowest and its highest; `lowFt` and `highFt` are the middle of those, in feet above sea level, and `models` is how many counted. Null when no model has the whole day, or the forecast doesn't reach the end of tomorrow. A day counts only when the answer's hours for it run to 23:00 and number 24 (MEDI-557). Open-Meteo gives a whole answer one UTC offset, so it sends 24 hours for the days the clocks change too; an answer with a local clock's 23 or 25 hours would also count. The forecast page's daily chances of snow use the same rule ([ADR-0249](../architecture/adr/0249-clock-change-days-count-with-24-hours.md)). The Areas table shows today's daytime level from `days` instead (MEDI-641). The gusts in the daily email's weather lines come from the summary bundle; its overview table has today's wind and gust from `days`, through the same Go code (MEDI-767).
- **Likely range** (MEDI-636): one model far from the rest made the lowest-to-highest range too wide to use. `average` is the mean of the models' totals. `likelyLow` and `likelyHigh` are their 25th and 75th percentile, straight-line between the two closest models; with fewer than 4 models they are the lowest and highest. `modelsSplit` is true when the highest model is at least twice the lowest and 4 inches or more above it. The limits are constants in `today.go`.
- **The three days** (MEDI-640, [ADR-0269](../architecture/adr/0269-glance-day-ranges.md)), in `glance_days.go`. Each value is worked out for each model in consensus, then given as `average`, `likelyLow` and `likelyHigh` by the likely range rule above. A model that lacks an hour a value needs is left out of that value only. With one model far from the rest, the average can fall just outside the likely range. Daytime is 06:00 to 18:00.
  - `high` and `low`: the highest and lowest temperature of the whole day.
  - `gust`: the strongest gust of the whole day. `peaksAt` is the hour when the average of those models is highest (the first, on a tie), and `windFromDeg` their mean direction then.
  - `wind`: the average of the daytime hours' sustained wind.
  - `freezing`: the highest daytime freezing level.
  - `sky`: each model's word is Snow or Rain when 0.01 inches of water or more falls as that in at least 3 daytime hours (snow wins a tie). Otherwise it is the cloud seen most: Sunny up to 2 eighths of the sky, Partly cloudy up to 5, Cloudy above. A shorter wet spell counts as cloudy. `word` is the word most models have, `agree` how many have it and `models` how many have a word; a tie goes to the first of Snow, Rain, Cloudy, Partly cloudy, Sunny. These are the words of the forecast page's day cards, whose word comes from the point's weather code instead, so the two can differ.
  - A day the clocks change has its own 23 or 25 hours: each row is read at the UTC offset the answer gives, then put on the area's local date. A day the answer doesn't reach the end of has only its `date`.
- **Good snow** (MEDI-636): `goodSnow.reason` is one sentence, such as "9″ of dry snow by Friday, light wind", sent only when all of these hold. `averageInches` (before rounding) and `lastDay` (an English weekday) are its snow and day as their own fields, so the Areas page can write the sentence in the account's units (MEDI-897); it doesn't read `reason` (MEDI-899). The rules are starting values, kept as constants in `goodsnow.go`:
  - 6 inches or more average over the next 3 days;
  - a snow ratio of 12:1 or drier: the models' snow over their snow water for the 3 days, as the email's snow type word works it out;
  - peak gusts under 25 mph over the 3 days, the middle of the models' highest, each from a model with a gust for every hour;
  - the freezing level below the default elevation in every hour of the 3 days, each hour the middle of the models that have one;
  - avalanche danger today and tomorrow both known and below High, with no avalanche warning in effect. Danger that isn't known (no zone, off-season, expired, a link-only center, or a forecast that rates only one of the days) never counts as low. A day is known only when all three bands are rated.
  - US ratings carry no date, only "current" and "tomorrow". For a morning forecast they count only on the day it was published, in the area's time zone. It is still valid after midnight, but its "tomorrow" is by then today, so the new tomorrow is not known. An evening forecast is one published at 15:00 or later that lasts until noon the next day or longer. Its "current" day is the day after it was published, so its ratings count only on that day. On the evening it comes out, today's rating is no longer in it, so today is not known and the flag is left out until midnight.
  - An avalanche watch doesn't hold the flag back: the rule reads the center's ratings for today and tomorrow, and the row says "Avalanche watch" beside it.
- **Rain or thaw note** (MEDI-636): `thawNote` is for the first day in the next 3 with an hour whose freezing level (the middle of the models, by hour) is above the default elevation. `precipitation` is true when, in such an hour of that day, the models average 0.01 inches of water or more. `text` names the first wet hour's part of the day, "Rain possible Thu afternoon", or the first hour's when it is dry, "Thaw Thu afternoon". Before 06:00 it says "early Thu"; from 18:00, "Thu evening". Rain on a later day is not mentioned.
- **Which day a US rating is for** (MEDI-638): US ratings say only "current" and "tomorrow", and a forecast can still be valid when its "current" day is not today. `OnDay` in `glance.go` names each rating for the day it is now in the area's time zone, by the same day rule as the good-snow label. After midnight a morning forecast's "tomorrow" becomes `today`, and `tomorrow` is `null`. On the evening an evening forecast comes out, its first day is `tomorrow`; `today` is then the next item's. `level`, `day` and `rowDanger` follow. With no publish time or time zone the center's words are kept. The email uses the same code.
- **Today's danger in the evening** (MEDI-885): Colorado replaces its forecast at 4:30 PM with one for the next day, and Avalanche Canada does the same in the afternoon. Until midnight in the area's time zone, `today` is then the danger for today in the last forecast that was in force today: one Medi [saved](avalanche-history.md), or a later update the source still has. `endedToday` says so: `endedAt` is when that forecast ended (its own end, or the new one's publish time if that came first) and `until` is the midnight, both local with their offset. `rowDanger`, the row's colour and the sort count it. With none found, or when Firestore or the source can't be read, `today` is `null` and `endedToday` is left out. Nothing is kept beside an expired forecast.
  - **Where:** `avalanche.KeepToday` (`keeptoday.go`) wraps the avalanche service, and `internal/avalanchehistory/savedday` reads Firestore and asks the source for updates the morning's runs didn't see, so a rating that was replaced during the day is never shown: avalanche.org's list of the center's forecasts, or Avalanche Canada's forecasts as they were a minute before the new one was published. When those don't rate today for the zone, because the evening forecast was reissued or today's ended before it came out, Medi asks for an earlier time, at most 4 calls a zone. A saved Canadian rating that Avalanche Canada doesn't confirm is not shown. It finds the zone in that morning's zone map, because Colorado and Canada regroup their zones from day to day. A look-up waits at most 3 seconds, is kept in memory (1 hour; 15 minutes for none; 1 minute after a failure), and one process makes at most 5,000 a UTC day, each at most 4 queries. Each answer of a source is kept for an hour (1 minute after a failure). After a 403 or 429 that source gets no call from the process for an hour, for any center. One process makes at most 500 of these calls a UTC day.
  - **Same rule:** the forecast page, the [alerts](avalanche-alerts.md) and [Claude's tools](claude-avalanche-tools.md) use the same wrapped service. The daily email goes out in the morning, when the live forecast rates today, and uses the same day rule without the saved forecasts. The AI summary's input stays the live forecast alone.
  - The good-snow label stays off on such an evening: a rating from a forecast that ended doesn't count as known.
- **Row danger** (MEDI-636): `rowDanger` is the highest band of today and tomorrow, 1 to 5. It is left out when neither day is rated. A link-only zone's map rating names no day, so it is only in `avalanche.level`.
- **Station:** the nearest of the stations `GET /snow/stations` lists ([snow stations](snow-stations.md)), with its own caches.

### Open-Meteo calls

The daily limit must never run out ([ADR-0132](../architecture/adr/0132-area-glance-reads-the-saved-forecast.md)):

1. If the area's full forecast is in the forecast page's memory cache and fresh, it is used. No call, unless its request for the air aloft failed: then the glance asks for that again as in steps 2 and 3, normally 1 weighted call and at most once a minute for a point, and uses it with the page's forecast, so both show the same snow. If it fails again, the page's forecast is used as it is.
2. Otherwise the glance's own caching client is asked for the same full forecast, under the same key: its memory, then the forecast saved in Firestore by the page, the digest or another API instance (ADR-0115). No call when one was saved in the last 3 hours.
3. Only when nothing is saved does it call Open-Meteo, for the forecast and the wind and temperature aloft its snow ratio needs (never the conditions request), spending from its own share of the daily budget: a quarter of `MEDI_OPENMETEO_DAILYCAP`. The answer is saved, so the page then reuses it.
4. If that call can't be made (the share is used up, or a failure), a cached full forecast up to 12 hours old is used; else the weather part says `daily_limit` or `failed`.

A forecast costs 9 weighted calls: 8 for the models and 1 for the air aloft, for 14 days. A point whose USGS elevation lookup fails adds 1 call for Open-Meteo's elevation. When that call is refused at the limit, the answer is `daily_limit` too.

## Architecture

- **API domain:** `internal/weather/today.go` (`TodayService`: the cache check, the glance's own forecast client, the day's totals, the windows and the freezing level), `internal/weather/glance_days.go` (the three days' temperature, sky, wind and freezing level), `internal/weather/goodsnow.go` (the good-snow rule with its constants, and the rain or thaw note; the entry point gives it the avalanche danger as plain numbers) and `internal/avalanche/glance.go` (`Glance`: the highest rating of the first rated day, each day's bands, the row's danger, the problems, and the status of every answer without one). All have unit tests with fakes and a fixed clock.
- **API adapters:** `internal/providers/openmeteo`'s `CachingClient`, twice: the page's, read with `Cached` and `CachedStale` (no call), and the glance's, built in `weather.NewTodayService` over the client's forecast call alone, with a quarter of the shared budget and the same Firestore store. `cmd/api/app.go` builds the page's forecast cache and gives it to both services. The small snow and wind request the glance once made is deleted.
- **Saved areas:** the `areas.Store` port gains `Get` (one document read, another user's area is not found), with the Firestore adapter and the in-memory fake.
- **API entry point:** `cmd/api/areaglance.go` reads the area, then asks for the weather, the avalanche danger, the nearest station and the snowpack at once. For the snowpack it calls `Start` on `snowpack.SummaryKeeper` (`internal/snowpack/lastgood.go`), then `Wait` once the other parts are done, at most `glanceSnowpackWait` (4 seconds) from the start. The recent avalanches are read beside all of these, with `avalanchelog.Service.Recent`.
- **Live and saved snowpack:** `SummaryKeeper` asks `SeasonService.GetSnowpackSummary` for the live summary and saves it in Firestore through `internal/snowpack/firestoresummary`. When the live one fails, or isn't in after a quarter of a second, it reads the saved one too. `Wait` returns the live summary if it came in time, else the saved one.
- **Web domain:** `app/areas/glance.ts` holds the answer's types, words a danger answer without a rating (`dangerLine`) and decides whether to show the daily-limit sentence; `app/areas/compare.ts` words and sorts the table's cells and builds the rows of an area's other elevations. No React or network code.
- **Web adapter:** `getAreaGlance` in `lib/medi-api-client.ts` (20-second timeout). The answer is untrusted: every field is checked; a negative amount, a low above the high, an unknown status or an odd shape counts as not loaded, and a level off the scale is no level. A table field the API leaves out or sends as null is null. A malformed `snowpack`, snow window, value in `days`, `goodSnow`, `thawNote`, `rowDanger` or `recentAvalanches` is dropped to null and the row still loads (MEDI-637); any other field that is there but malformed (a band off the scale) counts as not loaded.
- **Web entry point:** `app/areas/page.tsx` asks for every area's glance at once after reading the list and passes the promises to the table (`areas-table.tsx`), where each row has its own Suspense boundary, so the browser never calls the API (ADR-0032). The daily-limit sentence (`area-glance.tsx`) has its own boundary and waits for every glance, holding up nothing else.
- **Rename and delete** refresh the page, so every row's glance is asked for again; each answer then comes from the API's caches (the two forecast caches, the avalanche and station caches, and the location lookup), not from Open-Meteo.
- Tests: `internal/snowpack/lastgood_test.go`, `internal/snowpack/firestoresummary/firestoresummary_test.go`, `internal/weather/today_test.go`, `internal/weather/glance_days_test.go`, `internal/weather/clock_change_test.go`, `internal/weather/goodsnow_test.go`, `internal/avalanche/glance_test.go`, `cmd/api/areaglance_test.go`, the areas store tests; `app/areas/glance.test.ts`, `app/areas/compare.test.ts`, `lib/glance-client.test.ts`, and the page tests in `app/areas/page.test.tsx`.
