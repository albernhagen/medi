# Weather forecast API

`GET /weather/forecast?latitude=…&longitude=…` returns every weather model's hourly and daily forecast for a point in the US or Canada. It is the route behind the model comparison on the live forecast page; the models are listed in [forecast models](forecast-models.md). Security notes: [weather-forecast-api.md](../security/weather-forecast-api.md).

## Product

- The API looks up the point first (elevation, place name, time zone), then asks for the forecast at that elevation. `point.elevationSource` is `usgs`, or `open-meteo` when USGS failed and the elevation is Open-Meteo's approximate 90 m model ([elevation fallback](elevation-fallback.md)).
- Values are in US units for every point, Canadian ones too: °F, inches, feet (snow depth, freezing level, elevation) and mph. `units` names the unit of each kind of value.
- `models` lists the models with data, each with a short name (NBM, ECMWF, AIFS, GFS, AIGFS, GEM, ICON, RRFS), whether it is the primary model, its `kind` (`blend`, `conventional` or `ai`) and `inConsensus` (false only for AIGFS: leave it out of any low, middle or high across models; the middle of precipitation, snowfall and snow water is the average of the models in consensus, and of temperature, wind and gusts their median, MEDI-334). A model with no value at all is left out; the others stay, even when the primary model is the one missing. Outside NBM's and RRFS's area (White Pass, BC, for one) the answer has no NBM or RRFS entry.
- `hourly.times` are the start of each hour in the point's time zone, with the UTC offset (`2026-02-19T00:00:00-07:00`). For each model and hour: temperature, precipitation, snow water, rain water, snowfall, snow depth, wind speed, gust and direction, cloud cover and freezing level.
- **Snow water and rain water** split precipitation ([ADR-0123](../architecture/adr/0123-eight-forecast-models-in-two-open-meteo-requests.md)). For NBM and RRFS, rain water is the model's rain and snow water the rest. For the others, snow water is Open-Meteo's snowfall over 7 and rain water the rest. Neither goes below 0. Showers are not used: in ECMWF and AIFS they include convective snow.
- `conditions` is one value set for the point per hour, aligned with `hourly.times`: apparent temperature, relative humidity, precipitation probability, low, middle and high cloud, visibility (ft), weather code (WMO) and `isDay`. It comes from a second, smaller Open-Meteo request with no models; when that request fails, `conditions` is left out and the rest of the answer is unchanged.
- **Snowfall is snow depth worked out by Medi** ([ADR-0109](../architecture/adr/0109-snow-depth-from-model-water-and-snow-ratio.md)). Open-Meteo's snowfall assumes 7 inches of snow per inch of water for every model but NBM. Medi takes each model's snow water back out (`snowfall / 7`) and multiplies it by the hour's snow ratio: NBM's own ratio in a cold, wet 6-hour block (at most 28°F, at least 0.05 in of water, limited to 5 to 25), else one from the median temperature of the models in consensus (15 at 20°F or colder, 13 at 25°F, 9 at 30°F, 6 at 34°F or warmer, straight lines between), else 12. NBM's and RRFS's own snowfall is kept. `hourly.snowRatio` has the ratio used for each hour, one number per entry in `hourly.times`. `hourly.snowRatioSource` says where each hour's ratio came from, one per time: `nbm`, `temperature` or `default` (MEDI-327). It comes from the same Open-Meteo answer, with no extra call. The page explains the math from it: [water and the snow math](forecast-water-and-snow-math.md). Daily snowfall adds up these hours.
- `daily.dates` are local dates. `daily.sunrise` and `daily.sunset` give the point's times per date (RFC 3339 with offset), null without conditions. For each model and day: high, low, snowfall, precipitation, maximum wind and maximum gust, and `partial`, true when the model has values for only some of the day's hours (its totals are too low to show as the day's).
- A missing value is `null`, never 0. A model that doesn't report gusts (AIFS, AIGFS) has `null` gusts; one with no freezing level (only GFS, ICON and RRFS send it) has `null` there.
- `fetchedAt` says when the data came from Open-Meteo; it can be up to 12 hours old while the daily call limit is reached or Open-Meteo fails. `source` holds the credit line Open-Meteo's licence asks for: name, link and licence (CC BY 4.0).

## Errors

| Status | When                                                           | Body                                                 |
| ------ | -------------------------------------------------------------- | ---------------------------------------------------- |
| 400    | Latitude or longitude missing, not a number or out of range    | `error`                                              |
| 404    | The point is outside the US and Canada                         | `error`, `code: "not_covered"`                       |
| 503    | The Open-Meteo daily call cap is reached and nothing is cached | `error`, `code: "daily_limit"`, `Retry-After` header |
| 502    | A provider failed                                              | `error`, a fixed sentence                            |

## How it works

- `apps/api/cmd/api/weather.go`: the handler, the response types (camelCase JSON, separate from the domain structs) and the mapping from `weather.Forecast`. Hourly and daily values are one array per model per field, aligned with `times` or `dates`.
- `apps/api/internal/weather/snowratio.go`: the hourly snow ratio and the conversion, used by the forecast, the dashboard line and the ensembles. It builds new snowfall columns; the cached Open-Meteo answer is never changed. Tests: `snowratio_test.go` (the Red Mountain Pass numbers, every fallback, the limits, the 6-hour blocks and the unchanged cache).
- `apps/api/internal/weather/models.go`: `AllModels` gives each model's short name, kind, consensus flag and order.
- Swagger (`/swagger/index.html`) lists the route and its response shape; regenerate after changing the types by running `go run github.com/swaggo/swag/cmd/swag@v1.16.4 init -g docs.go -o ../../docs --parseDependency` in `apps/api/cmd/api` (the version in `go.mod`).
- Tests: `apps/api/cmd/api/weather_test.go` (the Open-Meteo snapshot end to end, missing hours, partial days, missing gusts, a missing primary model, a point with no NBM, 400, not covered, the daily limit, provider failures and the Swagger listing).
