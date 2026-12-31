# Security: benchmark site forecasts

Covers the `benchmark` command, which keeps the forecasts of a few fixed places (MEDI-367, [ADR-0237](../architecture/adr/0237-benchmark-site-forecasts.md), [feature](../features/benchmark-sites.md)).

No new trust boundary: other jobs already call the same Open-Meteo hosts and the same Firestore database.

## Entry points

- **Entry point:** `benchmark` command (`apps/api/cmd/benchmark`)
- **Who can reach it:** A developer on their own machine (`demo-` project). No prod job runs it yet
- **Authn/authz:** `demo-` project: the Firestore emulator. Real project: the job's metadata server token for Firestore. No other credentials, no inbound port
- **Note:** Reads and writes `forecastRecords`, `openMeteoAnswers` and `benchmarkOpenMeteoCalls`. `firestore.rules` deny all three to every client. The records hold public places and numbers, no user data

## Mitigations in place

- Spending: at most 450 weighted Open-Meteo calls a UTC day, counted in Firestore before each call. No call is made when the count can't be read or written. One run makes at most three calls a site, for at most 6 sites, and starts no site after 4 minutes.
- The site list comes from `config.yaml` in the image and is checked before any call. Site IDs are lower-case words, so a document ID can't leave the collection. The command takes no place from its arguments.
- Open-Meteo's answers go through the same client, timeout and size cap as the forecast page's. Only numbers and dates from them are stored.
- A benchmark record's ID starts with `benchmark_` and a saved area's with a number, so neither job can overwrite the other's.

## Open risks

| ID         | Risk                                                                                                                                                                                                                                                | Severity | Status | Owner | Mitigation / next step                                                                                                                                                                                    |
| ---------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-367 | The build could not reach Open-Meteo, so the one request for all five ensembles over 15 days is tested only against made-up answers. If Open-Meteo refuses it, records are stored without ensembles. If it sends only some, records hold only those | low      | open   | Andy  | Check the first run: exit code 0 and, on each site's record, `complete: true` and all five ensemble IDs under `models`: `GfsEnsemble`, `EcmwfEnsemble`, `GemEnsemble`, `EcmwfAiEnsemble`, `GfsAiEnsemble` |
