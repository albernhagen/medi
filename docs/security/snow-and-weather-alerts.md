# Security: snow and weather warning alerts

Covers the snow and weather warning rules of the alert check (`apps/api/internal/alerts/alertcheck/weather.go`, `alertjob/warnings.go`; MEDI-589, [ADR-0335](../architecture/adr/0335-snow-and-weather-warning-alerts.md), [feature](../features/snow-and-weather-alerts.md)). The check itself, its sends and its records: [avalanche-alerts.md](avalanche-alerts.md).

## Entry points

No new way in. Two outside sources are now read by the alert check too:

| Entry point                                      | Who can reach it | Authn/authz             | Note                                                                         |
| ------------------------------------------------ | ---------------- | ----------------------- | ---------------------------------------------------------------------------- |
| Outbound: `api.weather.gov`, `api.weather.gc.ca` | The check        | None; Medi's User-Agent | The clients the pages use: 2 MB answers, a daily request cap, 5-minute cache |

## Mitigations in place

- **Only the title is quoted.** Of a warning, a message carries the source's title, stripped of control characters, cut at 100 characters and escaped in the HTML, and the event's times. Its text is never sent, and the credit links are fixed addresses in the code.
- **A flood of warnings can't flood a person.** Everything new for an area is one notification and one part of one email, under the check's daily caps. A notification that would be too long ends with how many are left.
- **No spend in the check.** Snow comes only from a forecast already saved in Firestore. The check holds no Open-Meteo or Claude client. The digest saves those forecasts inside its own caps: 60 points a run and 1,500 weighted Open-Meteo calls a day.
- **Records stay without personal data.** A snow alert's record also holds the inches it told of.
- **Safety of the content.** The warning is the weather service's, with its name and times. A failed read is logged and never told as "no warnings".

Risks: [R-MEDI-589](risks/R-MEDI-589.md) (a warning in Canada taken for an earlier one, or told twice).
