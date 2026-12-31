# Area elevations

A saved area can follow up to three elevations of one place, and the forecast and chances routes can answer for any of them without asking Open-Meteo again (MEDI-348, [ADR-0161](../architecture/adr/0161-derived-elevation-forecast.md)). A tourer at Red Mountain Pass (11,018 ft) can follow the pass and the slope 1,500 ft above it. The API holds the elevations; the web's switch, editor and Areas table rows are [forecast-elevations.md](forecast-elevations.md) (MEDI-350). Security notes: [area-elevations.md](../security/area-elevations.md).

One in, one out: adds a field to areas and two area routes. Nothing goes: the area's single `elevationFeet` stays, since it is the place's own elevation and the first entry of the list.

## Product

### Elevations on an area

- Every area answer has `elevations`: 1 to 3 entries of `{"label", "feet"}`. The first is always the place's own elevation, the same as `elevationFeet`. It can be relabelled but never removed, and its feet always follow the place.
- `POST /areas` takes an optional `elevations` list. Left out, the area follows only the place's own, labelled `Place`.
- `PUT /areas/{id}/elevations` with `{"elevations": [...]}` replaces the whole list. The first entry's `feet` is ignored. Every other entry needs `feet`.
- Limits: at most 3 entries (400 `too_many_elevations`). Each entry but the first must be between 0 and 20,500 ft and within 6,000 ft of the place's own (400 `invalid_elevation`, also for a missing `feet`). A label is trimmed and at most 60 characters with no control characters (400 `invalid_elevation_label`). An empty label becomes `Place` for the first and the feet for the others (`12,518 ft`). When any entry is refused, nothing changes.
- An area saved before this change reads as one entry, the place's own.
- An area not yet linked to its place (its own elevation is not known) answers 409 `no_own_elevation`; the next read links it.
- Reading an area not yet linked to its place gives an empty `elevations` list, never a first entry at 0 ft. The answer to the save itself is the one exception: it uses the location lookup's elevation, which the extra elevations were checked against.
- An extra elevation is checked against the lookup's elevation when a new area is saved without a place ID. If the area is then linked to a place that was already there at another elevation, an extra that is now more than 6,000 ft from the place's own is left out of every answer, since the forecast route would refuse it. The stored list is not changed, and `PUT /areas/{id}/elevations` replaces it.

### Suggested elevations

`GET /areas/{id}/elevations/suggested` returns `{"elevations": [...]}`: the place's own, and `1,500 ft up` when that is within 20,500 ft. Medi holds no ski area base or top elevations yet, so it suggests none. The route reads only the stored area and makes no outside call.

### Forecast at another elevation

`GET /weather/forecast` and `GET /weather/probabilities` take an optional `elevationFeet`. With it, the answer is worked out from the forecast at the point's own elevation; Medi never fetches Open-Meteo for the other elevation. Open-Meteo's own `elevation` parameter only moves the temperature by a fixed 0.65°C per 100 m, and a fetch per elevation would cost a full new set of calls (about 10 forecast and 45 ensemble calls).

- **What moves:** every model's temperature, and the point's feels-like temperature, by 0.65°C per 100 m (3.57°F per 1,000 ft). Then Medi reruns its rain or snow split and snow ratio at the moved temperature, and works out snowfall, snow totals, daily highs, lows and totals again.
- **The rain or snow split:** each model's own split at the place is moved with the temperature. Medi's snow share is 1 at 32°F or colder, 0 at 38°F or warmer, and a straight line between. Going colder only turns rain into snow, in step with that share; going warmer only turns snow into rain. So a 33°F rain hour at the pass is all snow 1,500 ft up (27.6°F), and a cold hour stays snow with its own ratio, usually higher.
- **The snow ratio:** from the models' median moved temperature and the air 400 m above the other elevation, with the same rule as at the place. NBM's own 6-hour ratio is for the place's own elevation, so it is not used.
- **NBM and RRFS** send their own snowfall. At another elevation, their snowfall is their moved snow water times that hour's ratio, and the answer's notes say so.
- **What stays:** water, wind, gusts, cloud, humidity, visibility, the weather code, snow depth and the freezing level (a height, not a value at the point).
- **The chances:** the same two stored ensemble answers. Members send no temperature, so each member's split moves with the forecast's median temperature at the other elevation, and its snow ratio is that forecast's. The forecast and the ensembles are each read once at the place's own elevation: from the cache when they are stored, else fetched once there.
- **The answer** has `point.elevation` set to the elevation asked for, `derived: true`, `derivedFromElevation` (the place's own) and `notes`, starting with: "Worked out from the forecast at 11,018 ft. Temperature and the rain or snow line follow the height. Water and wind are the same at every elevation, because the models can't tell them apart." Without `elevationFeet`, `derived` is false and the other two are left out.
- `elevationFeet` that is not a number, outside 0 to 20,500 ft or more than 6,000 ft from the point's own is 400 `invalid_elevation`, with no forecast call. Asking for the point's own elevation is the usual answer, not derived.
- A terrain correction fitted at a station's own elevation (MEDI-338, not built yet) must not be shown as a correction for another elevation.

## Architecture

- **Domain, areas** (`apps/api/internal/areas`): `Elevation`, `NormaliseElevations` (limits, labels, the place's own first), `Service.SetElevations` and `Service.SuggestedElevations`. Every read fills the first entry from the place's elevation. The `Store` port gains `SetElevations`.
- **Adapters:** `internal/areas/firestoreareas` keeps `elevations` on the area document as an array of `{label, feet}` maps and replaces it with a masked patch. `internal/areas/areastest` has the in-memory version.
- **Domain, weather** (`apps/api/internal/weather/elevation.go`): `TemperatureShiftF`, `ValidElevation`, the snow share, `GetForecastAtElevation` and the column work (`derivedSnowColumns`), which builds new columns and never changes the cached answer. `ensemble.go` has `GetProbabilitiesAtElevation`, which moves each member's split. The ports `Service`, `ForecastSource` and `ProbabilityService` each gain the new method, and every fake is updated.
- **Routes:** `cmd/api/areas.go` (`PUT /areas/{id}/elevations`, `GET /areas/{id}/elevations/suggested`), `cmd/api/weather.go` and `cmd/api/probabilities.go` (`elevationFeet`, `DerivedElevationInfo`).
- **Tests:** `internal/weather/elevation_test.go` (the lapse rate, a 33°F rain hour becomes snow, a cold hour gets a higher ratio, water, wind, cloud and freezing level unchanged, one provider call at the place's own elevation, out of range, the cache unchanged, feels-like), `internal/weather/ensemble_test.go` (a rain member becomes snow up high with no new call), `internal/areas/areas_test.go`, `internal/areas/firestoreareas/firestoreareas_test.go`, `cmd/api/areas_test.go` and `cmd/api/elevation_test.go` (through the real caching client: one Open-Meteo call for the own and two derived answers).
