# Security: Alerts page

Covers the `/notifications` page, its server actions for the alerts and its place in the sign-in return path (MEDI-585, [feature](../features/notifications-page.md)). The API routes behind it are in [alert-choices.md](alert-choices.md). The "Morning email" group is in [morning-email-time.md](morning-email-time.md).

## Entry points

| Entry point                                | Who can reach it                  | Authn/authz                                                                 | Note                                                                                                                  |
| ------------------------------------------ | --------------------------------- | --------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| `GET /notifications` page (web server)     | Anyone who can reach the web site | `medi_session` cookie; none, or one the API refuses, redirects to sign-in   | Rendered on the server; the browser never calls the API (ADR-0032)                                                    |
| `?area=` in its address                    | Anyone, in a link                 | n/a                                                                         | Only picks which of the person's own areas is open. It must match `[A-Za-z0-9_-]{1,100}` and is never sent to the API |
| Save server action, one area               | Anyone who can reach the web site | The same cookie, sent to the API's `PUT` route; Next.js checks the `Origin` | The id must match the same pattern before it joins a URL                                                              |
| Save server action, every area             | Anyone who can reach the web site | The same                                                                    | Changes only the token user's areas                                                                                   |
| Sign-in return path `next=/notifications…` | Anyone, in a link                 | n/a                                                                         | The check of [areas-dashboard.md](areas-dashboard.md), with one more fixed path                                       |

## Mitigations in place

- **The user is the token's.** Nothing the browser sends names a user. The API answers 404 for another person's area.
- **Choices are checked twice.** The web server rebuilds the choices from six known alerts, two switches each, a level of 3 to 5 and 1 to 36 inches, and drops anything else. The API checks them again.
- **Untrusted answers.** The API's areas and choices are checked field by field and capped at 100 areas. React escapes the names.
- **A failed save is never shown as saved**, so nobody relies on an avalanche alert they don't have.
- **Notification permission** is asked only after a press on "Turn on notifications". Devices and the service worker are in [phone-notifications.md](phone-notifications.md).

## Open risks

None new. Repeated saves are bounded by the API's [rate limit](rate-limit.md) (R-MEDI-582 in [alert-choices.md](alert-choices.md)).
