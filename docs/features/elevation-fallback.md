# Elevation fallback when USGS fails

Every forecast starts with the point's elevation, and the weather models are asked for the forecast at that elevation. Before MEDI-132 the elevation came only from USGS, so when USGS was slow or down the whole forecast page failed. On 2026-12-25 a new point at Rogers Pass (51.3014, -117.52) failed after 29 seconds with a USGS 504, while the web page gives up at 20 seconds. Now Medi waits at most 8 seconds for USGS, then uses Open-Meteo's elevation model and says so on the page. Decision: [ADR-0061](../architecture/adr/0061-open-meteo-elevation-fallback.md). Security notes: [elevation-fallback.md](../security/elevation-fallback.md).

## Product

- When USGS answers, its elevation is used, as before, and Open-Meteo is not asked for one.
- When USGS fails or takes longer than 8 seconds for a point in the US or Canada, Medi asks Open-Meteo's elevation API (`GET https://api.open-meteo.com/v1/elevation?latitude=…&longitude=…`). It answers in metres from a 90 m grid, which can be hundreds of feet off on steep ground.
- `GET /weather/forecast` names the source in `point.elevationSource`: `usgs` or `open-meteo`. `GET /location/forecast-point` has the same field.
- The forecast page footer then reads "at about 10,318 ft" and adds: "The elevation is from Open-Meteo's 90 m elevation model, because USGS didn't answer. On steep ground it can be hundreds of feet off."
- A fallback elevation is kept for 1 hour, then USGS is asked again. A USGS elevation is kept for 30 days, as before.
- Each fallback call spends 1 weighted call from the one shared Open-Meteo daily budget ([call budget](open-meteo-call-budget.md)). When the budget is used up, or Open-Meteo answers with its daily-limit 429, no elevation call is made.
- When both fail, the answer is the same error as before: a 502 from `GET /weather/forecast`, a 500 from `GET /location/forecast-point`, and "couldn't load" on the page. The failure is kept for 1 minute.
- Coverage still comes first: a point outside the US and Canada, a place with no country, or a place lookup that failed never calls the fallback.

## How it works

- `apps/api/internal/providers/usgs/client.go`: the USGS client times out after 8 seconds (`usgs.Timeout`); the forecast and the other providers keep the shared 30 seconds. The fallback waits for the place lookup, on purpose: asking early would spend budget on points Medi doesn't cover. So a very slow OpenStreetMap can still make the page time out, as it could before.
- `apps/api/internal/providers/openmeteo/elevation.go`: `Client.GetElevation` reads the answer and treats an empty list, `{"error":true,...}` or a non-200 as a failure. `BudgetedElevationClient` spends `ElevationRequestCost` (1) from the shared `DailyBudget` before each call. The call gives up after 4 seconds (`ElevationTimeout`), so USGS and the fallback together take at most 12 of the page's 20 seconds. After Open-Meteo's minute or hour limit, elevation calls wait as long as the forecast's do and spend nothing.
- `apps/api/internal/location/location.go`: the location service's `FallbackElevationProvider` port. `fetchElevation` asks USGS, then, for a covered point only, the fallback. `elevationTTL` sets how long each answer is kept.
- `apps/api/cmd/api/app.go` passes the one `DailyBudget` to the location service.
- `apps/web/lib/medi-api-client.ts` reads `elevationSource` (missing means `usgs`, for an older API); `app/forecast/view.ts` and `forecast-screen.tsx` show it.
- Tests: `internal/location/fallback_test.go`, `internal/providers/openmeteo/elevation_test.go`, `internal/providers/usgs/client_test.go`, and the web's `view.test.ts`, `page.test.tsx` and `weather-forecast-client.test.ts`.
