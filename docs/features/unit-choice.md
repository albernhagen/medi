# Choice of inches or metric

Each account can store whether it reads Medi in inches or metric, and the API says which one applies (MEDI-897, [ADR-0385](../architecture/adr/0385-unit-choice-on-the-users-document.md)). This is the stored choice, its API and the number formatting. The [daily email](daily-digest.md#inches-or-metric) follows it (MEDI-900), and so does the [Areas page](areas-dashboard.md#inches-or-metric), with the add-place sheet and the elevation editor (MEDI-899), and an area's [Maps view](area-maps.md) (MEDI-811). The [forecast page](length-units.md#the-forecast-page-in-metric) (MEDI-898) and the [Alerts page](notifications-page.md) (MEDI-901) follow it too. People choose with the [switch in the footer](length-units.md#product) (MEDI-901). Security notes: [unit-choice.md](../security/unit-choice.md).

One in, one out: adds one stored field and one write route. Nothing goes, because no route wrote an account-wide preference. It uses `GET /me` and the `users/{uid}` document instead of a new read route or store.

## Product

The units are the first of these that applies:

1. the saved choice;
2. metric, when the account has saved areas and all of them are in Canada;
3. inches.

| Route           | Body                  | Success                                                          |
| --------------- | --------------------- | ---------------------------------------------------------------- |
| `PUT /me/units` | `{"units": "metric"}` | 200 `{"units": "metric"}`, saved on the caller's own account     |
| `GET /me`       | none                  | 200 with `units`, `imperial` or `metric`, beside who the user is |

- **Refused, and nothing is saved** (400): any other value, also `Metric` or none (`invalid_units`); a body that isn't a JSON object, a value that isn't text, or more than 4 KB (`invalid_request`).
- **Not saved** (503 `units_unavailable`): Firestore failed.
- **`GET /me` never fails because of the units.** When the choice or the saved areas can't be read, or both together take over 2 seconds, it answers 200 with `imperial`, and the API logs the reason without the email.

## Architecture

- **Domain** (`apps/api/internal/units`): `Decide` is the rule, `Service.For` reads what it needs within `MaxWait` (2 seconds) and `Service.Set` checks and saves a choice. The saved areas are read only when there is no choice. The ports are `Store` (the choice) and `Areas` (the time zone of each saved area).
- **Adapters:** `internal/units/firestoreunits` keeps the choice in the field `units` on `users/{uid}` and names only that field, so `areasChangedAt` and `devicesChangedAt` stay. The saved areas' and devices' writes name only their own fields too. `areaZones` in `cmd/api/units.go` joins the areas store with the offline time zone lookup; it skips `areas.Service`, whose list can also look points up and write. `internal/units/unitstest` has the in-memory store.
- **Routes:** `apps/api/cmd/api/units.go` and `me.go`.
- **Daily email:** `recipientUnits` in `cmd/digest/areas.go` reads the choices through the same store and decides with the same `Decide`, over the areas in the email.
- **Web formatter** (`apps/web/lib/units.ts`, [length-units.md](length-units.md)): `temperature`, `temperatureRange`, `speed`, `speedRange` and `elevation` take the units as their last argument, like `distance`. In metric, 32°F is 0°, 10 mph is 16 km/h and 11,018 ft is 3,358 m. Without the argument they write °F, mph and feet, as the pages that don't follow the choice do. The Areas and forecast pages follow it ([MEDI-898](length-units.md#the-forecast-page-in-metric)).
- **Web pages:** `accountUnits` in `app/admin/load.ts` reads the units from the `GET /me` answer the navigation uses, and gives `imperial` when it can't. The page puts them in `AccountUnits` (`components/account-units.tsx`), a React context, which lasts for one render and so never mixes two people's requests. A component reads them with `useUnits` and passes them to the formatter.
- **Good snow:** the sentence "9″ of dry snow by Friday, light wind" is built in the API, in inches. `GET /areas/{id}/glance` also gives its snow and day as `goodSnow.averageInches` and `goodSnow.lastDay` ([area-glance.md](area-glance.md)), and the email's area data has them as `GoodSnowIn` and `GoodSnowDay`, so each writes its own units. The email does in metric, and the Areas page in both.
- **Tests:** `internal/units/units_test.go`, `internal/units/firestoreunits/firestoreunits_test.go`, `cmd/api/units_test.go`, `cmd/api/areaglance_test.go`, `cmd/digest/overview_test.go`, `internal/digest/overview_test.go` and `apps/web/lib/units.test.ts`.
