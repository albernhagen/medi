# Security: avalanche alerts

Covers the alert check (`apps/api/internal/alerts/alertcheck`, `firestorealerts`, `alertjob`), the `alerts` command and the digest's step that runs it (MEDI-587, [ADR-0323](../architecture/adr/0323-avalanche-alerts.md), [feature](../features/avalanche-alerts.md)).

## Entry points

| Entry point                               | Who can reach it                                  | Authn/authz                                                  | Note                                                                                                 |
| ----------------------------------------- | ------------------------------------------------- | ------------------------------------------------------------ | ---------------------------------------------------------------------------------------------------- |
| `alerts` command, demo- project           | A developer on their own machine                  | None; needs both emulators                                   | Refuses `MEDI_RESEND_APIKEY`; email goes only to a local Mailpit                                     |
| `alerts` command, real project            | Nothing starts it yet; a later Cloud Run job will | The job's own service account; no inbound port, no API route | Refuses emulator settings, `-smtp` and `-from`; errors name a setting, never its value               |
| The digest's alert step                   | The digest job                                    | The digest's                                                 | At most 1 minute; can't change the digest's exit code                                                |
| Outbound: Resend                          | The check, real project only                      | `MEDI_RESEND_APIKEY`                                         | The digest's adapter; at most 20 alert emails a UTC day inside the shared 50                         |
| Outbound: push servers                    | The check                                         | A token signed with `MEDI_PUSH_PRIVATEKEY`                   | [phone-notifications.md](phone-notifications.md): known hosts only, 200 notifications a person a day |
| Outbound: avalanche.org, Avalanche Canada | The check                                         | None; Medi's User-Agent                                      | The avalanche service, with its cache and time limits                                                |
| Outbound: the weather services            | The check                                         | None; Medi's User-Agent                                      | [snow-and-weather-alerts.md](snow-and-weather-alerts.md)                                             |

## Mitigations in place

- **Only invited people.** The check walks the invite list and asks it again right before each email and each notification. If the list can't be read, nothing is sent.
- **Only their own areas.** Areas and devices are read under the account's user ID, and a notification goes only to the account the area belongs to.
- **No flood.** Each alert is claimed before it is sent; without a claim nothing goes. Two daily caps bound the emails and the notifications, and a run stops when more than 100 people are invited.
- **No personal data in the records.** `alertSent` holds the kind of alert, the route, a time and, for snow, the inches told. The person, area and event are only in the document's ID, as one SHA-256 hash. Logs name a person by a short hash and never hold an area's name, an address or a key.
- **Text from outside is never quoted.** Of a forecast, messages carry the danger level in Medi's own words, the publish time and the center's name, which is stripped of control characters, cut at 100 characters and escaped in the HTML. An avalanche warning's text is not sent.
- **Links go only to Medi**, built from `MEDI_PUBLIC_URL`.
- **No spend.** The check holds no Open-Meteo or Claude client; a test fails on a request to any other host.
- **Safety of the content.** Ratings are the center's, never Medi's own prediction, never from an expired forecast, and come with no advice.

Risks: [R-MEDI-587](risks/R-MEDI-587.md) (an alert that doesn't arrive).
