# Security: shared summaries

Covers the stored AI summaries (MEDI-184, [ADR-0084](../architecture/adr/0084-shared-summaries-by-share-key.md)): `apps/api/internal/summary/store.go` (the port and the service) and `apps/api/internal/summary/firestoresummaries` (the adapter). `GET /areas/{id}/summary` serves them (MEDI-185), and the digest job reads them (ADR-0094).

## Entry points

| Entry point                               | Who can reach it                           | Authn/authz                                                               | Note                                                                          |
| ----------------------------------------- | ------------------------------------------ | ------------------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| Firestore document `summaries/{shareKey}` | The API process; the digest job reads only | Each one's Cloud Run service account; `firestore.rules` deny every client | One GET per request; one PATCH per new summary; a browser can't read or write |

No new credential and no new outbound host: the adapter uses the same Firestore client as saved areas.

## What is untrusted

- The stored summary is Claude's answer, after `ParseConditions` and `ApplySafety` checked it. It is display text only.
- A stored document is read back as data: strict JSON decoding, no unknown fields, every field required.
- The share key is a SHA-256 prefix the builder makes (`sk1-…`); the adapter refuses any key that is not a valid document ID before calling Firestore.

## Mitigations in place

- A stored summary's ride and avoid items are never served once the avalanche forecast behind it expired or was replaced, including when the daily cap is reached; tests cover replaced, expired and unreadable forecasts.
- The safety check runs again on every stored summary before it is returned.
- Spend: at most one call per share key at a time per instance, and none while a usable summary is stored. The daily cap (ADR-0079) still bounds every call.
- If the store can't be read, no call is made. None is made while the avalanche forecast is expired and not yet replaced.
- If only the summary's write is refused, each request can call again, up to the daily cap; when all writes fail, the count can't be written and no call is made.

## Open risks

| ID         | Risk                                                                                                                                      | Severity | Status   | Owner | Next step                                                                      |
| ---------- | ----------------------------------------------------------------------------------------------------------------------------------------- | -------- | -------- | ----- | ------------------------------------------------------------------------------ |
| R-MEDI-184 | Two API instances can each make a call for the same share key at once (the lock is per instance), spending two calls; the last write wins | low      | accepted | Andy  | Add a Firestore lease on the document if Cloud Run runs more than one instance |
