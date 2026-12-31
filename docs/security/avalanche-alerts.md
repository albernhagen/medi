# Security: avalanche alerts

Covers the alert check (`apps/api/internal/alerts/alertcheck`, `firestorealerts`, `alertjob`), the `alerts` command, the prod job `medi-alerts` that runs it and the digest's step that runs the same check (MEDI-587, [ADR-0323](../architecture/adr/0323-avalanche-alerts.md); MEDI-590, [ADR-0337](../architecture/adr/0337-alert-check-every-30-minutes.md); [feature](../features/avalanche-alerts.md)).

## Entry points

| Entry point                               | Who can reach it                                                                     | Authn/authz                                                                                                                                                       | Note                                                                                                                                     |
| ----------------------------------------- | ------------------------------------------------------------------------------------ | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------------------------------- |
| `alerts` command, demo- project           | A developer on their own machine                                                     | None; needs both emulators                                                                                                                                        | Refuses `MEDI_RESEND_APIKEY`; email goes only to a local Mailpit                                                                         |
| `alerts` command, real project            | `medi-alerts`, the prod Cloud Run job, which Cloud Scheduler starts every 30 minutes | The job's own service account, `medi-alerts`: Firestore, sign-in accounts read only, the Resend key and the phone notification key; no inbound port, no API route | Refuses emulator settings, `-smtp` and `-from`; errors name a setting, never its value; one task, no retry, 4 minutes 45 seconds at most |
| The digest's alert step                   | The digest job, unless `MEDI_DIGEST_ALERTS=off`, as in prod                          | The digest's                                                                                                                                                      | At most 1 minute; can't change the digest's exit code                                                                                    |
| Outbound: Resend                          | The check, real project only                                                         | `MEDI_RESEND_APIKEY`                                                                                                                                              | The digest's adapter; at most 20 alert emails a UTC day inside the shared 50                                                             |
| Outbound: push servers                    | The check                                                                            | A token signed with `MEDI_PUSH_PRIVATEKEY`                                                                                                                        | [phone-notifications.md](phone-notifications.md): known hosts only, 200 notifications a person a day                                     |
| Outbound: avalanche.org, Avalanche Canada | The check                                                                            | None; Medi's User-Agent                                                                                                                                           | The avalanche service, with its cache and time limits                                                                                    |

## Mitigations in place

- **Only invited people.** The check walks the invite list and asks it again right before each email and each notification. If the list can't be read, nothing is sent.
- **Only their own areas.** Areas and devices are read under the account's user ID, and a notification goes only to the account the area belongs to.
- **No flood.** Each alert is claimed before it is sent; without a claim nothing goes. Two daily caps bound the emails and the notifications, and a run stops when more than 100 people are invited.
- **No personal data in the records.** `alertSent` holds the kind of alert, the route and a time. The person, area and event are only in the document's ID, as one SHA-256 hash. Logs name a person by a short hash and never hold an area's name, an address or a key.
- **Text from outside is never quoted.** Of a forecast, messages carry the danger level in Medi's own words, the publish time and the center's name, which is stripped of control characters, cut at 100 characters and escaped in the HTML. A warning's text is not sent.
- **Links go only to Medi**, built from `MEDI_PUBLIC_URL`.
- **No spend.** The check holds no Open-Meteo or Claude client; a test fails on a request to any other host.
- **Safety of the content.** Ratings are the center's, never Medi's own prediction, never from an expired forecast, and come with no advice.

Risks: [R-MEDI-587](risks/R-MEDI-587.md) (an alert that doesn't arrive).
