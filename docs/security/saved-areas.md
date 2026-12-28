# Security: saved areas

Covers the `GET /areas`, `POST /areas`, `PATCH /areas/{id}` and `DELETE /areas/{id}` routes, the `users/{uid}/areas` documents and the shared Firestore client `apps/api/internal/firestorerest` (MEDI-96, [ADR-0067](../architecture/adr/0067-saved-areas-in-firestore.md)).

## Entry points

| Entry point                        | Who can reach it                  | Authn/authz                                                                       | Note                                                                                                               |
| ---------------------------------- | --------------------------------- | --------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| `/areas` routes                    | A signed-in, invited user         | The sign-in middleware (ADR-0062); the user ID comes only from the verified token | Every read and write is under the caller's own `users/{uid}`; another user's area answers 404                      |
| Outbound: Firestore REST API       | The API, on an `/areas` request   | Cloud Run service account token from the metadata server; emulator: admin `owner` | 5-second timeout per call, 1 MB answer cap; at most 5 tries of a create's transaction, 1.5 seconds of waits in all |
| Outbound: location lookup          | The API, on a valid `POST /areas` | n/a (USGS, Nominatim, Open-Meteo fallback)                                        | Cached by the location service; skipped for a full user or a bad name                                              |
| Firestore from a browser or client | Anyone with the project ID        | `firestore.rules`: deny every read and write                                      | Unchanged; rules don't bind the API's service account                                                              |

## Mitigations in place

- **No cross-user access.** The handlers never read a user ID from the request. A token's user ID that can't be a document ID (slash, `.`, `..`, `__x__`, control characters, over 128 bytes) is refused with 403 before any Firestore call, and URL path segments are escaped, so a crafted ID can't reach another path. Area IDs must be 20 letters and digits; any other is 404 without a call.
- **Bounded data and spend.** At most 25 areas per user, checked before the location lookup and again in a transaction that conflicts with any other create for the same user. Names are at most 60 characters; bodies at most 4 KB. A list reads one page of at most 100 documents. This caps the Open-Meteo calls the summary and email will spend per user.
- **Errors without personal data.** The shared client's errors drop the URL, which holds the user ID. The handlers log the error, not the user ID or the name.
- **Fail closed.** Any Firestore answer the adapter doesn't expect is 503 `areas_unavailable`; nothing is saved on an error.

## Open risks

| ID          | Risk                                                                                                                                                                                            | Severity | Status | Owner | Mitigation / next step                                                                                                                                                                                         |
| ----------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-96   | The API now writes to Firestore, so at deploy (M8) its service account needs `roles/datastore.user`, not read-only access (R-MEDI-94-2); a bug in the API could then change the invite list too | medium   | open   | Andy  | 2026-12-28: granted in `infra/prod/identities.tf` with no condition, so the API's account can write the invite list (R-MEDI-94-2). Add an IAM condition or a separate database if the list must stay read-only |
| R-MEDI-96-2 | An invited user can create and delete areas in a loop: each create may cost a location lookup (USGS, Nominatim, sometimes Open-Meteo) for a new point                                           | low      | open   | Andy  | The per-client rate limit owed before deploy (R3, R-MEDI-95); lookups are cached and the Open-Meteo fallback spends from the daily cap                                                                         |
