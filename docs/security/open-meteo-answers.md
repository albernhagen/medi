# Security: saved Open-Meteo answers and the API's daily call count

Covers the Open-Meteo answers saved in Firestore and shared by the API and the digest, and the API's daily Open-Meteo count in Firestore (MEDI-274, [ADR-0115](../architecture/adr/0115-open-meteo-answers-and-daily-count-in-firestore.md)): `apps/api/internal/providers/openmeteo` (the `Store` port and the cache core), `internal/providers/openmeteo/firestoreanswers` (the adapter) and `internal/digest/firestoreopenmeteo` (`NewAPI`).

## Entry points

| Entry point                                          | Who can reach it               | Authn/authz                                                       | Note                                                                                                  |
| ---------------------------------------------------- | ------------------------------ | ----------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| Firestore documents `openMeteoAnswers/{sha256}`      | The API process and the digest | Cloud Run's service accounts; `firestore.rules` deny every client | Read before an Open-Meteo call, written after one; 1-second timeout each; gzipped body at most 700 KB |
| Firestore documents `apiOpenMeteoCalls/{YYYY-MM-DD}` | Only the API process           | Cloud Run's service account; `firestore.rules` deny every client  | Read and written in one transaction before each Open-Meteo call; no call when it fails                |

No new credential: both use the Firestore token the API and the digest already have.

## What is untrusted

- A saved answer is Open-Meteo's public forecast text as Medi received it. It holds a rounded point (about 1 km), the time zone and model values; no user, email or area name. The request key in the document names the same.
- The saved body is read back as JSON into the same response types as a live answer, so a changed document can show wrong forecasts but can't run anything.

## Mitigations in place

- Only the API's and the digest's service accounts reach Firestore; `firestore.rules` deny every browser and mobile client both collections.
- The document ID is the SHA-256 of the whole request key, and the read checks the saved key matches, so an answer is never served for another point, day count, variable or model list.
- A body that does not unzip, is over 32 MB unzipped, or does not decode is treated as no answer and logged; Open-Meteo is asked instead.
- A Firestore failure or timeout on a saved answer never fails a forecast and adds at most 2 seconds (1 second to read, 1 to write).
- The API's daily count fails closed: when it can't be read or written, no Open-Meteo call is made (as the digest's already does), so a broken Firestore can't let the API pass 8,000 calls a day.
- `expiresAt` (fetch time plus 24 hours) lets a Firestore TTL policy delete old answers. Answers over 12 hours old are never served.

## Open risks

| ID           | Risk                                                                                                                                                                                                                                                                 |
| ------------ | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-274   | Anyone with write access to the Firestore database (the service accounts, or a person with the project's IAM roles) could change a saved answer, and every user would see that forecast for up to 3 hours (6 for ensembles). Same trust as the rest of the database. |
| R-MEDI-274-2 | Without the TTL policy on `expiresAt` (set up in infra, not by this change), saved answers are never deleted. They are overwritten in place, one document per point and kind, so the collection grows only with new points.                                          |
