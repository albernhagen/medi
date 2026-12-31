# National Weather Service warnings for a US point

`GET /weather/alerts?latitude=&longitude=` returns the National Weather Service (NWS) warnings and watches in force at a US point, such as a Winter Storm Warning (MEDI-584). The daily email shows them for a US saved area as it shows Environment Canada's alerts for a Canadian one, and the [summary input](summary-input-bundle.md) has them. A Canadian point's alerts stay in [`GET /weather/town-forecast`](town-forecast.md), in the same shape. The [weather warning alert](snow-and-weather-alerts.md) tells people of new ones (MEDI-589). The route replaces nothing: no other one has US warnings. No web page shows them yet.

## Product

- Each alert has `id`, `replaces`, `type` (`warning` or `watch`), `name` (the title), `text` (what is expected, then NWS's advice), `status`, `severity`, `areas`, `publishedAt`, `startsAt`, `expiresAt`, `eventEndsAt`, `issuer`, `url` and `avalanche`. Environment Canada's alerts have the same fields; it gives no severity, start or replaced messages, so there `severity` and `startsAt` are `null` and `replaces` is empty.
- Only warnings and watches are kept, by the last word of NWS's event name. Advisories, statements and outlooks are left out. So are tests, cancelled messages, and events that have ended. A warning that starts later is in the list.
- **When it ends.** `expiresAt` is when this message stops being valid, often hours before the event ends, because NWS sends a new one by then. `eventEndsAt` is when the event ends, or `null` when NWS gives no end. An alert goes when its event ends, or without an end when its message expires. One with neither time is kept, since dropping it could hide a warning.
- **Updates.** NWS sends an update as a new message with a new `id`. `replaces` holds the ids of the earlier messages, so a notification can tell an update from a new warning. When a message and its update are both in NWS's answer, only the update is returned.
- **Avalanche warnings** come through this feed too, with `avalanche` true. The email and the summary leave one out when the avalanche center's own notice of the same kind is in effect, and keep it otherwise, such as after a failed avalanche read.
- `url` is the point's page on forecast.weather.gov, which lists its warnings with their text.
- Warnings come first, then the most severe.

## Answers

| Case                                                                     | Status | Body                                                                                            |
| ------------------------------------------------------------------------ | ------ | ----------------------------------------------------------------------------------------------- |
| NWS answered                                                             | 200    | `{"alerts": [...]}`; an empty list means there are none                                         |
| Out-of-range or missing coordinates                                      | 400    | `{"error": "..."}`                                                                              |
| Point outside the US and its territories                                 | 404    | `{"error": "...", "code": "not_covered"}`; NWS not called                                       |
| NWS failed, timed out, sent something unusable, or the daily cap is used | 502    | `{"error": "... could not be read: whether there are any is unknown", "code": "source_failed"}` |

In the email a failed read shows as "Medi could not read the National Weather Service's warnings this morning. Check weather.gov before you go." A point outside the US and Canada is not a failed read: the email says "Medi did not check weather warnings for this area, because it looks to be outside the United States." In the summary input the alerts section is marked missing.

## Architecture

- `apps/api/internal/weather/alerts.go` (domain) has the alert type both countries share and `USAlertService`: it checks the point, filters and orders the messages, and caches NWS's answer for 5 minutes per point (4 decimals, 1,000 points), a failure for 1 minute. Requests that arrive together share one call. The filter runs on every answer, so a cached warning goes when it ends.
- **In the US** is decided offline from the point's time zone (`internal/timezone/us.go`), as for Canada. Nothing guarantees that NWS refuses a foreign point rather than answering with an empty list, which would read as "no warnings".
- `apps/api/internal/providers/nws` (adapter) calls `https://api.weather.gov/alerts/active?point=lat,lon`, reads at most 2 MB and sends at most 20,000 alert requests a UTC day per process. An answer that isn't a list of alerts, or an alert with no id or name, is an error.
- `apps/api/internal/summary/builder.go` puts the alerts in a US area's bundle, which the daily email reads. A new or updated warning changes the bundle's hash, so it can lead to a new AI summary under the same limits as any other change.
- The API, the email job and the alert check each keep their own cache in memory.
- The test data is made up in NWS's documented shape, not recorded.
- Decision: [ADR-0226](../architecture/adr/0226-nws-warnings-share-the-canadian-alert-type.md). Security: [US weather warnings](../security/us-weather-warnings.md).
