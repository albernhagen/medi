# Security: choice of inches or metric

Covers `PUT /me/units`, the `units` in `GET /me`'s answer and the `units` field on `users/{uid}` (MEDI-897, [ADR-0385](../architecture/adr/0385-unit-choice-on-the-users-document.md), [feature](../features/unit-choice.md)).

## Entry points

| Entry point                                             | Who can reach it                  | Authn/authz                                                                                          | Note                                                       |
| ------------------------------------------------------- | --------------------------------- | ---------------------------------------------------------------------------------------------------- | ---------------------------------------------------------- |
| `PUT /me/units`                                         | A signed-in, invited user         | The sign-in middleware (ADR-0062); the user ID comes only from the verified token                    | Writes one field of the caller's own `users/{uid}`         |
| `GET /me`                                               | A signed-in, invited user         | The same                                                                                             | Reads the caller's own choice and, without one, areas      |
| The units switch's server action (web server, MEDI-901) | Anyone who can reach the web site | The `medi_session` cookie, sent on to `PUT /me/units`; none, or one the API refuses, goes to sign-in | Refuses anything but the two words before it calls the API |

The daily email job also reads the choice, for the accounts of each person it is about to email (MEDI-900, [daily-digest.md](daily-digest.md)). It never writes it.

The Areas, forecast and Alerts pages and the footer read the units from `GET /me` on the web server, with the caller's own session (MEDI-899). "Edit elevations" sends the units back with its save, from the browser: anything but `metric` counts as inches, and they only pick the wording of a refusal. The heights it sends are feet, checked by the web server and again by the API.

## Mitigations in place

- **Nobody else's account.** The route takes no user ID, in the address or the body. The ID from the token is checked before it becomes a Firestore path.
- **Two words only.** Exactly `imperial` or `metric` is stored; anything else is 400 and changes nothing. Bodies are at most 4 KB.
- **Another site can't change the units.** Next.js checks the `Origin` of the switch's action, and the action names no user. One press is one save and one page load, and the API's [rate limit](rate-limit.md) bounds the rest.
- **Other fields stay.** The write names only `units`, so it can't change `areasChangedAt` or `devicesChangedAt`, which hold the limits on saved areas and devices.
- **Sign-in doesn't depend on it.** The token and invite checks run first and are unchanged. A failed or slow read of the units gives inches after at most 2 seconds, never a 503.
- **Logs** hold the failure only: no email, user ID or saved point.

## Open risks

- [R-MEDI-897](risks/R-MEDI-897.md): a signed-in user can call `GET /me` in a loop and use up the day's free Firestore reads.
