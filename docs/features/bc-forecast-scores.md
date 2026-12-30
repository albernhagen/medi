# Forecast scores in British Columbia

A saved area in British Columbia now gets forecast scores from the same route as a US area: each weather model's water forecast against the water measured at the nearest British Columbia snow station (MEDI-373, [ADR-0178](../architecture/adr/0178-bc-stations-in-forecast-scores-and-measured-water.md)). The nightly measured water job also stores those stations' daily water, for saved areas and for the Rogers Pass benchmark site.

One in, one out: no new route, page, setting or store. British Columbia's stations are a second network inside the existing scores route, forecast page section and `measuredWater` collection.

## Product

- `GET /areas/{id}/forecast-scores` ([forecast scores](forecast-scores.md)): when no SNOTEL station is within 25 miles and the area is near British Columbia, the answer uses the nearest British Columbia Automated Snow Weather Station within 25 miles.
  - `station.network` is `BC snow station` (or `SNOTEL`), `station.id` the province's id, such as `2A06P`, and `station.url` the province's dataset page.
  - `sources` lists `Province of British Columbia, Automated Snow Weather Stations` with `attribution`: "Contains information licensed under the Open Government Licence - British Columbia." A SNOTEL answer has no `attribution`.
  - The period is the 60 UTC days ending yesterday.
  - Each day's measured water follows the nightly job's rule: the larger of the gauge gain and the snow pillow gain, floored at 0; the pillow alone where there is no gauge; no value when neither has readings on the day and the day before.
- No British Columbia station within 25 miles: 200 with `status: "no_station"`, as for a US area.
- The forecast page's accuracy section (still behind `MEDI_ACCURACY_ENABLED`, see [forecast accuracy](forecast-accuracy.md)) now asks for a British Columbia point too. It names the station with its network ("Mount Abbott, a BC snow station") and shows the licence line under the station line.
- An Alberta point: the section says "Alberta is not covered yet: Medi has no Alberta snow station data it can read, so it can't score the models here." No call is made. The Alberta spike found no usable feed ([MEDI-372](../spikes/MEDI-372.md)).
- Other Canadian points: no section, as before.

## Nightly measured water

- For each saved area near British Columbia, the job also finds the nearest British Columbia station within 15 miles and 1,500 ft of the area, besides the nearest SNOTEL station.
- Benchmark sites are recorded every night, after the saved areas: Rogers Pass (51.3009, -117.5195, 4,364 ft). Their elevation is fixed, so they need no lookup.
- Each station's last 7 UTC days ending yesterday go to `measuredWater/BC:{id}_{date}`, with `network: "BC snow station"`. SNOTEL documents now carry `network: "SNOTEL"`.
- A failed British Columbia list or station read is logged; the run is not marked complete, so the next digest run that day tries again. The log line `measured water: recorded` adds `bc_stations` and `bc_list_failed`.

## Architecture

- `apps/api/internal/snowpack/bcstations.go`: `InBCArea` and `NearestBCStation`, the province box and nearest-station rule shared with `GET /snow/stations`.
- `apps/api/internal/forecastscore/sources`: `Stations` falls back to `BC` (a `BCNetwork` port) when SNOTEL has no station in range; `MeasuredWater` reads a British Columbia station through `BCDailyWater`, which applies `measuredwater.Gains`. Tests: `sources_test.go`.
- `apps/api/internal/measuredwater`: `Options.BC` (the `BCProvider` port), `BenchmarkSites`, `Area.ElevationFt` and `Day.Network`; `recordBC` and `bcDays` store the British Columbia days. Tests: `bc_test.go`.
- `apps/api/internal/measuredwater/firestorewater`: writes `network`.
- `apps/api/cmd/api/app.go`: one `bcsnow.Client` for the snow stations route and the scores. `apps/api/cmd/digest/main.go`: the digest's own client.
- `apps/api/cmd/api/forecastscores.go`: `station.network` and the per-network `sources`.
- `apps/web/app/forecast/forecast-accuracy.ts`, `accuracy-section.tsx` and `apps/web/lib/medi-api-client.ts`: the network, the licence line and the Alberta sentence. A British Columbia station's link must be on `open.canada.ca`.

## Security

See [British Columbia snow stations](../security/bcsnow.md): the digest job now calls the province's hosts too, under the same caps.
