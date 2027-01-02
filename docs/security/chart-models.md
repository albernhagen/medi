# Security: the account's choice of chart models

Covers `GET` and `PUT /chart-models`, the web server's save action and the field `hiddenModels` on `users/{uid}` (MEDI-428, [ADR-0950](../architecture/adr/0950-chart-models-on-the-account.md), [feature](../features/model-key.md)).

## Entry points

| Entry point                          | Who can reach it          | Authn/authz                                                                       | Note                                                                          |
| ------------------------------------ | ------------------------- | --------------------------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| `GET /chart-models`                  | A signed-in, invited user | The sign-in middleware (ADR-0062); the user ID comes only from the verified token | Reads one field of the caller's own document                                  |
| `PUT /chart-models`                  | A signed-in, invited user | The same                                                                          | Writes that field only; a user ID in the body or the address is ignored       |
| `saveChartModelsAction` (web server) | A browser with a session  | The session cookie's token, passed on to the API; Next.js checks the Origin       | The list is checked before the API is called, and the API checks it once more |

## Mitigations in place

- **Bounded data.** At most 20 ids of 1 to 64 letters and digits, in a body of at most 4 KB. A refused body changes nothing.
- **Never shown as text.** The ids are only compared with the forecast's own models. One that matches none has no effect.
- **Other fields are safe.** Every write has an update mask with this one field, so `areasChangedAt` and `devicesChangedAt`, which saved areas and devices rely on, stay as they are.
- **Nothing in the logs.** Errors hold no user ID, and the list is never logged.

## Open risks

- [R-MEDI-428](risks/R-MEDI-428.md): saves in a loop can use up the day's free Firestore writes.
