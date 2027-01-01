# Alert choices

Each person can choose, for each saved area, which alerts they want and whether by email, phone or both (MEDI-582, [ADR-0250](../architecture/adr/0250-alert-choices-on-the-area.md)). This is the stored data and its API. People choose on the [Alerts page](notifications-page.md) (MEDI-585). The [daily email](daily-digest.md) reads the email switch of `daily`: an area with it off is left out (MEDI-586). The [alert check](avalanche-alerts.md) reads the phone switch of `daily`, `danger`, `avalancheWarning` and `newForecast` (MEDI-587), [`snow` and `weatherWarning`](snow-and-weather-alerts.md) (MEDI-589), and [`newVideo` and `forecastAfterEmail`](email-follow-ups.md) (MEDI-783). Security notes: [alert-choices.md](../security/alert-choices.md).

One in, one out: adds three routes and one field on the area document. Nothing goes, because Medi had no per-area alert settings.

## Product

| Type                 | What it alerts to                                                    | Email | Phone | Amount                      |
| -------------------- | -------------------------------------------------------------------- | ----- | ----- | --------------------------- |
| `daily`              | The morning summary of the area                                      | on    | off   | none                        |
| `danger`             | Avalanche danger at or above `level`                                 | off   | on    | `level` 3 to 5, default 4   |
| `avalancheWarning`   | A warning from the avalanche center                                  | off   | on    | none                        |
| `newForecast`        | A newly published avalanche forecast                                 | off   | off   | none                        |
| `snow`               | `inches` or more forecast over the next 24 hours                     | off   | off   | `inches` 1 to 36, default 6 |
| `weatherWarning`     | A warning from the weather service                                   | off   | off   | none                        |
| `newVideo`           | Chris Tomer's new video, once it has a summary for the area          | on    | off   | none                        |
| `forecastAfterEmail` | Today's avalanche forecast, when the daily email went out without it | on    | off   | none                        |

The Email and Phone columns are the defaults.

| Route                           | Body                 | Success                                                 |
| ------------------------------- | -------------------- | ------------------------------------------------------- |
| `GET /areas/alert-choices`      | none                 | 200, one entry for each of the caller's areas           |
| `PUT /areas/{id}/alert-choices` | `{"choices": {...}}` | 200, that area's entry                                  |
| `PUT /areas/alert-choices`      | `{"choices": {...}}` | 200, the same as the `GET`, every area with the choices |

An entry is `{"areaId": "...", "choices": {"daily": {"email": true, "phone": false}, "danger": {"email": false, "phone": true, "level": 4}, ...}}`, always with all eight types. The lists are `{"areas": [entry, ...]}`, oldest area first.

- **A `PUT` replaces every choice.** A type, switch or amount left out goes back to its default, so a client sends all it shows. `{"choices": {}}` is all defaults.
- **All areas at once:** every area changes or none does. An area saved later starts with the defaults.
- **Refused, and nothing is saved** (400): an unknown type (`invalid_alert_type`); a `level` that is not 3 to 5, or on a type other than `danger` (`invalid_alert_level`); `inches` not 1 to 36, or on a type other than `snow` (`invalid_alert_inches`); no `choices`, a field Medi doesn't know, or a value of the wrong kind such as `3.5` (`invalid_request`).
- **Not yours:** another user's area, or one that doesn't exist, is 404 `not_found`.
- **Deleting an area** deletes its choices.
- The sign-in, body size and database errors are those of the other area routes ([saved-areas.md](saved-areas.md)).

## Architecture

- **Domain** (`apps/api/internal/alerts`): the types, the limits and the `defaults` table, the one place to change them. `Normalise` checks what was asked and keeps only what differs from the defaults. `Changes.Choices()` lays stored changes over the defaults; it ignores a stored type or amount that is no longer allowed.
- **Areas** (`apps/api/internal/areas`): `Area.Alerts` holds the changes, so every reader of saved areas has them with no extra read: `area.Alerts.Choices()[alerts.Daily].Email`. `Service.SetAlerts` and `SetAllAlerts` set them through two new `Store` methods.
- **Adapters:** `internal/areas/firestoreareas` keeps the changes in the map `alertChoices` on `users/{uid}/areas/{areaId}`, for example `{"danger": {"email": true, "level": 3}}`. One area is a masked update. All areas is one transaction that reads the user's areas and updates each. An area with no `alertChoices` reads as the defaults. So does a value of the wrong kind; for the `daily` email switch it also sets `Area.DailyEmailUnread`, and the daily email then keeps every area. `internal/areas/areastest` has the in-memory version.
- **Routes:** `apps/api/cmd/api/alerts.go`.
- **Tests:** `internal/alerts/alerts_test.go`, `internal/areas/areas_test.go`, `internal/areas/firestoreareas/firestoreareas_test.go` and `cmd/api/alerts_test.go`. The emulator test beside the adapter covers one area and all areas ([saved-areas.md](saved-areas.md) has the command).
