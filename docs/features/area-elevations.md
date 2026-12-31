# Area elevations

A saved area can follow up to three elevations of one place, and the forecast and chances routes can answer for any of them without asking Open-Meteo again (MEDI-348, [ADR-0161](../architecture/adr/0161-derived-elevation-forecast.md)). A tourer at Red Mountain Pass (11,018 ft) can follow the pass and the slope 1,500 ft above it. The API holds the elevations; the web's "By elevation" table, switch, editor and Areas table rows are [forecast-elevations.md](forecast-elevations.md) (MEDI-350). Security notes: [area-elevations.md](../security/area-elevations.md).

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

### The default elevation

One of an area's elevations is its default (MEDI-652, [ADR-0264](../architecture/adr/0264-default-elevation-per-area.md)): the one the Areas table's main row and the daily email use. One in, one out: it adds a field to areas and no route. It replaces the fixed rule that both always use the place's own elevation.

- Every area answer has `defaultElevationFeet`, the feet of one of its `elevations`: the place's own until the user picks another. It is `null` while `elevations` is empty.
- `PATCH /areas/{id}` with `{"defaultElevationFeet": 12518}` sets it, on the caller's own area only. Feet match to the whole foot. Sending the place's own goes back to the start.
- An elevation the area doesn't follow is 400 `not_an_area_elevation`, and an area not yet linked to its place is 409 `no_own_elevation`. A body with both `name` and `defaultElevationFeet` is 400 `invalid_request`. Nothing changes in any of them.
- When `PUT /areas/{id}/elevations` leaves the default out of the new list, the stored default is cleared and the place's own is used. Following that elevation again doesn't bring it back.
- When the default can't be worked out for the point (over 6,000 ft from the elevation the lookup gives it), the glance and the email use the place's own.
- The web shows the default in the Areas table, and it is picked under "By elevation" on the area's page (MEDI-653, [forecast-elevations.md](forecast-elevations.md)).

### Suggested elevations

`GET /areas/{id}/elevations/suggested` returns `{"elevations": [...]}`: the place's own, and `1,500 ft up` when that is within 20,500 ft. Medi holds no ski area base or top elevations yet, so it suggests none. The route reads only the stored area and makes no outside call.

### Forecast at another elevation

`GET /weather/forecast` and `GET /weather/probabilities` take an optional `elevationFeet`. With it, the answer is worked out from the forecast at the point's own elevation; Medi never fetches Open-Meteo for the other elevation. Open-Meteo's own `elevation` parameter only moves the temperature by a fixed 0.65°C per 100 m, and a fetch per elevation would cost a full new set of calls (about 9 forecast and 64 ensemble calls).

- **What moves:** every model's temperature, and the point's feels-like temperature, by 0.65°C per 100 m (3.57°F per 1,000 ft). Then Medi changes the rain or snow split, the snow ratio and the snowfall at the place's own elevation for the new temperature, and adds up snow totals, daily highs, lows and totals again ([ADR-0317](../architecture/adr/0317-another-elevation-starts-from-the-places-own-snow.md)). A higher elevation never shows less snow than a lower one.
- **The rain or snow split:** Medi's snow share is 1 at 32°F or colder, 0 at 38°F or warmer, and a straight line between. Every model but NBM and RRFS, and every ensemble member, has its water split by that share at the models' median temperature for the elevation, at the place's own elevation too ([ADR-0330](../architecture/adr/0330-ensemble-members-anchored-to-their-parent-model.md)). NBM's and RRFS's own split is moved with their temperature: going colder only turns rain into snow, in step with that share; going warmer only turns snow into rain. So a 38°F rain hour at the pass is all snow 2,000 ft up (30.9°F), and a cold hour stays snow with a higher ratio.
- **The snow ratio:** the hour's ratio at the place's own elevation, which is NBM's own in a cold, wet block, plus what Medi's temperature rule changes by between the two temperatures. It stays between 5 and 25. `hourly.snowRatioSource` says where it started.
- **NBM and RRFS** send their own snowfall. At another elevation it changes as much as the ratio does, and only the share that stays snow is kept. Rain that turns to snow is added at that hour's ratio. Open-Meteo sends 0 rain for both even in warm, wet hours, so their rain is the water their own snowfall leaves at the hour's ratio. The change never makes it more than 25 times the hour's water, unless they sent more than that. Snowfall they send for an hour with no water stays as sent higher up. The answer's notes say their snowfall was changed.
- **Missing values:** a model with no snowfall for an hour at the place has none at any elevation, so the same models count in every average.
- **What stays:** water, wind, gusts, cloud, humidity, visibility, the weather code, snow depth and the freezing level (a height, not a value at the point).
- **The chances:** the same two stored ensemble answers. Each member's own temperature moves by the same 0.65°C per 100 m, for the temperature bands only (MEDI-854). Each member's split comes from the forecast's median temperature at the other elevation, and its snow ratio is that forecast's. What warm wind aloft takes off the ratio is the same at every elevation. The forecast and the ensembles are each read once at the place's own elevation: from the cache when they are stored, else fetched once there.
- **The answer** has `point.elevation` set to the elevation asked for, `derived: true`, `derivedFromElevation` (the place's own) and `notes`, starting with: "Worked out from the forecast at 11,018 ft. Temperature and the rain or snow line follow the height. Water and wind are the same at every elevation, because the models can't tell them apart." Without `elevationFeet`, `derived` is false and the other two are left out.
- `elevationFeet` that is not a number, outside 0 to 20,500 ft or more than 6,000 ft from the point's own is 400 `invalid_elevation`, with no forecast call. Asking for the point's own elevation is the usual answer, not derived.
- A terrain correction fitted at a station's own elevation (MEDI-338, not built yet) must not be shown as a correction for another elevation.

## Architecture

- **Domain, areas** (`apps/api/internal/areas`): `Elevation`, `NormaliseElevations` (limits, labels, the place's own first), `Service.SetElevations` and `Service.SuggestedElevations`. Every read fills the first entry from the place's elevation. `Service.SetDefaultElevation` checks and stores the default, `Area.DefaultElevation` finds it in the list, and `WithOwnElevation` drops one that no longer fits. The `Store` port gains `SetElevations` and `SetDefaultElevation`.
- **Adapters:** `internal/areas/firestoreareas` keeps `elevations` on the area document as an array of `{label, feet}` maps and replaces it with a masked patch. `defaultElevationFeet` is a number beside it, there only when the default isn't the place's own. `internal/areas/areastest` has the in-memory version.
- **Domain, weather** (`apps/api/internal/weather/elevation.go`): `TemperatureShiftF`, `ValidElevation`, the snow share, `GetForecastAtElevation` and the column work (`derivedSnowColumns`), which changes the snow at the place's own elevation in new columns and never changes the cached answer. `ensemble.go` has `GetProbabilitiesAtElevation`, which splits each member's water at that elevation's temperature. The ports `Service`, `ForecastSource` and `ProbabilityService` each gain the new method, and every fake is updated.
- **Email job:** `cmd/digest/areas.go` passes each area's default, and `cmd/digest/elevations.go` works the weather out at it from the forecast in memory ([daily digest](daily-digest.md)).
- **Routes:** `cmd/api/areas.go` (`PATCH /areas/{id}`, `PUT /areas/{id}/elevations`, `GET /areas/{id}/elevations/suggested`), `cmd/api/weather.go` and `cmd/api/probabilities.go` (`elevationFeet`, `DerivedElevationInfo`).
- **Tests:** `internal/weather/elevation_test.go` (the lapse rate, a 33°F rain hour becomes snow, a cold hour gets a higher ratio, water, wind, cloud and freezing level unchanged, one provider call at the place's own elevation, out of range, the cache unchanged, feels-like), `internal/weather/elevation_snow_test.go` (no shift gives the stored forecast, and no model hour loses snow going up, on recorded, archived and odd values; January 2 and 3 at Red Mountain Pass; the Areas table's numbers), `internal/weather/ensemble_test.go` (a rain member becomes snow up high with no new call), `internal/areas/areas_test.go`, `internal/areas/firestoreareas/firestoreareas_test.go`, `cmd/api/areas_test.go`, `cmd/api/areaglance_test.go` and `cmd/digest/elevations_test.go` (the default elevation), and `cmd/api/elevation_test.go` (through the real caching client: one Open-Meteo call for the own and two derived answers).
