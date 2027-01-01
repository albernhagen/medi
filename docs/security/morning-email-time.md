# Security: when the daily email comes

Covers `GET` and `PUT /me/morning-email`, the field `morningEmail` on `users/{uid}` and the save on the Alerts page (MEDI-780, [ADR-0965](../architecture/adr/0965-each-person-has-their-own-email-send-time.md), [feature](../features/morning-email-time.md)).

## Entry points

| Entry point             | Who can reach it                  | Authn/authz                                                                       | Note                                              |
| ----------------------- | --------------------------------- | --------------------------------------------------------------------------------- | ------------------------------------------------- |
| `GET /me/morning-email` | A signed-in, invited user         | The sign-in middleware (ADR-0062); the user ID comes only from the verified token | Reads one field of the caller's own `users/{uid}` |
| `PUT /me/morning-email` | A signed-in, invited user         | The same                                                                          | Writes that one field                             |
| Save server action      | Anyone who can reach the web site | `medi_session` cookie, sent to the API; Next.js checks the `Origin`               | Checks the times before it calls the API          |

The daily email job reads the field for each invited person's accounts, with the Firestore access it already had. It never writes it.

## Mitigations in place

- **Nobody else's account.** The routes take no user ID. The ID from the token is checked before it becomes a Firestore path.
- **Only known values are stored.** Times must be exact `HH:MM` on the 15 minutes, in range. A time zone is at most 64 letters, digits and `/ _ + -`, so it can't leave the folder the zone files are read from, and it must load. `Local` and an empty name, which Go reads as the server's own zone and UTC, are refused. Stored values pass the same check when they are read.
- **Still one email a person a day.** The sent record and Resend's key go by the date in the person's zone. Someone who changes zones can move to the next date early and get that day's email sooner. They can only do this to their own inbox, and the run's send cap and the 50 sends a UTC day still hold.
- **Changing the zone doesn't spend more.** A new email costs what any does, inside the daily caps on Open-Meteo and Claude. A run with nobody due calls neither, except from 07:00 to 08:00 in Denver, when it collects history as every run did before, under the same caps.
- **It fails open on purpose.** Settings that can't be read count as 06:00 in Denver, so the person still gets an email, at most once for that date.
- **Logs** hold the failure and, in the job, the hashed recipient: no email, user ID, time or zone.

## Open risks

None new. Repeated saves are bounded by the API's [rate limit](rate-limit.md).
