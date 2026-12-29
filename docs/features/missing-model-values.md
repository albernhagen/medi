# Missing weather model values

Medi compares 5 weather models for a point ([forecast models](forecast-models.md)). When a model has no value for an hour or a day, the API leaves that model out for that time instead of reporting 0. Decision: [ADR-0044](../architecture/adr/0044-missing-model-values-are-left-out.md).

## Product

- A model past its forecast length, outside its area, or without a variable shows nothing for those hours, never 0°F, 0 mph or 0 in.
- A real 0 from Open-Meteo (0°F, no snow) is still shown as 0.
- If a model has no values at all for a point (for example NBM in northern BC, where Open-Meteo leaves its fields out), the other models still come back and the request does not fail. The API logs it: NBM at info level, any other model as one warning per Open-Meteo answer.
- Daily highs, lows and totals use only the hours a model has. A day with no hours for a model has no high, low or total for it. A day with only some hours is marked partial (`PartialDay`), so a page never shows its total as the whole day's.
- Snow water and rain water need the hour's precipitation and, for NBM and RRFS, their rain, or for the others their snowfall. Without them both are left out (ADR-0123).

## How it works

- `internal/providers/openmeteo/models.go` decodes every value column as a slice of pointers. A JSON `null` becomes `nil`; a column Open-Meteo did not send stays a nil slice.
- `internal/weather/columns.go` lists each model's columns once. `valueAt` returns false for a null, an absent column or an index past a short column's end, and the mapping in `service.go` only sets a model's key when it returns true.
- `cmd/snapshot` saves the raw Open-Meteo body through `openmeteo.Client.GetForecastRaw`, so `internal/weather/testdata/openmeteo_forecast_response.json` keeps the nulls. Until it is refreshed, its nulls after each model's run are filled in by hand (ADR-0044).
- Tests: `internal/weather/service_missing_values_test.go` (null, real 0, absent model, short column, daily values, no hours), `service_partial_day_test.go` (partial days, liquid precipitation, the recorded sample that still holds the dropped GraphCast and NAM columns), `internal/providers/openmeteo/model_values_test.go` (models with no value, and their log lines) and `internal/providers/openmeteo/models_test.go` (decoding).
