# Forecast scores per area

For one saved area, the API says how close each weather model's water forecast has been to the water measured at the nearest SNOTEL station (the USDA's automatic mountain snow stations), over the last 60 days, for forecasts made 1, 2 and 3 days ahead (MEDI-345, [ADR-0160](../architecture/adr/0160-forecast-scores.md)). This is the API only: no page or email shows it yet. With no SNOTEL station in range, an area near British Columbia is scored against the nearest British Columbia station ([BC forecast scores](bc-forecast-scores.md)).

One in, one out: this adds one API route and replaces nothing. No other route says how good a model has been.

## Product

- `GET /areas/{id}/forecast-scores`, signed in. It answers only for the caller's own area. Another user's area or a missing one is 404 with code `not_found`, like the other area routes. No token is 401.
- The period is the 60 days that end yesterday on the station's calendar. Today is left out: its water isn't all measured.
- For each of the forecast's 8 models and each days-ahead value (1, 2, 3):
  - `ratio`: forecast water divided by measured water, summed over the counted days. Above 1 means the model forecast too much.
  - `correlation`: how well the daily ups and downs match, -1 to 1.
  - `days`: the days with both a measured reading and a forecast value. A day missing either is left out, never counted as 0.
  - `measuredInches`, `forecastInches`: the sums behind the ratio.
- With fewer than 20 days or less than 1 in of measured water, `ratio` and `correlation` are null and `days` is still given. When the daily water does not vary, `correlation` is null.
- No SNOTEL station within 25 miles: 200 with `status: "no_station"`, no station and an empty `scores` list.
- Open-Meteo's daily calls used up: 503 `daily_limit`. SNOTEL or Open-Meteo failed: 502 `source_failed`.

Example (one score shown):

```json
{
  "areaId": "q3Xk9TzP2mLwR8sVb1Yc",
  "status": "ok",
  "station": {
    "id": "713",
    "name": "Red Mountain Pass",
    "network": "SNOTEL",
    "elevation": 11060,
    "distance": 0.5,
    "url": "https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713"
  },
  "from": "2026-10-31",
  "to": "2026-12-29",
  "minDays": 20,
  "minMeasuredInches": 1,
  "scores": [
    {
      "model": "gfs_seamless",
      "daysAhead": 1,
      "days": 54,
      "measuredInches": 6.2,
      "forecastInches": 7.1,
      "ratio": 1.15,
      "correlation": 0.81
    }
  ],
  "sources": [
    { "name": "USDA NRCS SNOTEL", "url": "https://wcc.sc.egov.usda.gov/" },
    { "name": "Open-Meteo", "url": "https://open-meteo.com/" }
  ]
}
```

## Architecture

- `apps/api/internal/forecastscore` (domain): `ScoreDays` and `ScoreAll` hold the rules; `Window` picks the 60 days; `Service` finds the station, asks for the measured water and the past forecasts, and caches the scores per station and day for 6 hours. Its ports are `StationFinder`, `MeasuredWater` and `ForecastWater`. Tests: `score_test.go`.
- `apps/api/internal/forecastscore/sources` (adapters): the nearest station from the snowpack service (the same as `GET /snow/depth`), measured water from SNOTEL's daily precipitation (element `PRCP`), and past forecasts from Open-Meteo's Previous Runs API, summed into the station's days. Tests: `sources_test.go`.
- `apps/api/internal/providers/openmeteo/previous_runs.go`: the Previous Runs call (`GetPreviousRuns`) and `BudgetedPreviousRunsClient`, which spends 10.6 weighted calls per request from a tenth of the daily cap (`forecastScoresCapShare` in `cmd/api/app.go`).
- `apps/api/cmd/api/forecastscores.go`: the handler. Tests: `forecastscores_test.go`.

## Security

See [the security note](../security/forecast-scores.md).
