# Security: shared summaries

Covers the stored AI summaries (MEDI-184, [ADR-0084](../architecture/adr/0084-shared-summaries-by-share-key.md)) and their dated copies (MEDI-676, [ADR-0254](../architecture/adr/0254-dated-summaries.md)): `apps/api/internal/summary/store.go` (the port and the service) and `apps/api/internal/summary/firestoresummaries` (the adapter).

## Entry points

| Entry point                                        | Who can reach it                   | Authn/authz                                                      | Note                                                                          |
| -------------------------------------------------- | ---------------------------------- | ---------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| Firestore document `summaries/{shareKey}`          | The API process and the digest job | Cloud Run's service account; `firestore.rules` deny every client | One GET per request; one PATCH per new summary; a browser can't read or write |
| Firestore document `summaryDays/{shareKey}_{date}` | The API process and the digest job | The same service account; `firestore.rules` deny every client    | One write per new summary; nothing reads it yet                               |
| Firestore document `summaryPoints/{point}_{date}`  | The API process and the digest job | The same service account; `firestore.rules` deny every client    | Written with the dated copy; `GET /history` reads only which dates exist      |

No new credential and no new outbound host: the adapter uses the same Firestore client as saved areas.

## What is untrusted

- The stored summary is Claude's answer, after `ParseConditions` and `ApplySafety` checked it. It is display text only.
- A stored document is read back as data: strict JSON decoding, no unknown fields, every field required.
- The share key is a SHA-256 prefix the builder makes (`sk2-…`); the adapter refuses any key that is not a valid document ID before calling Firestore. For a dated copy it also refuses a date that is not YYYY-MM-DD.
- A dated copy also holds the avoid list, whose titles and reasons carry the avalanche center's problem names, likelihood and size. It is display text, like the summary.

## Mitigations in place

- A stored summary's ride and avoid items are never served once the avalanche forecast behind it expired or was replaced, including when the daily cap is reached; tests cover replaced, expired and unreadable forecasts.
- The safety check runs again on every stored summary before it is returned.
- Spend: at most one call per share key at a time per instance, and none while a usable summary is stored. The daily cap (ADR-0079) still bounds every call.
- A failed call is not repeated for the same share key for 15 minutes (in memory, per instance).
- If the store can't be read, no call is made. None is made while the avalanche forecast is expired and not yet replaced.
- If only the summary's write is refused, each request can call again, up to the daily cap; when all writes fail, the count can't be written and no call is made.
- A dated copy is written after the latest summary, so a refused copy can't cause another call. It holds no user ID, area name or email, and not Colorado's regional discussion, which is never an input. Its share key is a hash.
- `summaryPoints` names the rounded point (about 1 km) in the clear, with the dates a summary was made there. It has no user ID or area name. `GET /history` shows those dates to signed-in accounts ([R-MEDI-683-2](risks/R-MEDI-683-2.md)).
- Dated copies never expire. The daily call cap (40) bounds how many a day can add.

## Open risks

| ID         | Risk                                                                                                                                      | Severity | Status   | Owner | Next step                                                                                                                                                                                      |
| ---------- | ----------------------------------------------------------------------------------------------------------------------------------------- | -------- | -------- | ----- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-184 | Two API instances can each make a call for the same share key at once (the lock is per instance), spending two calls; the last write wins | low      | accepted | Andy  | Add a Firestore lease on the document if Cloud Run runs more than one instance. The digest job can also ask at the same time as a page view (ADR-0313): one extra call, inside both daily caps |
