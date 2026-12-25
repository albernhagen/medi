# Security: weather probabilities route

Covers `GET /weather/probabilities` in the Go API (MEDI-89): `apps/api/cmd/api/probabilities.go`. It reads the point from the location service and the ensemble from Open-Meteo's ensemble host (`ensemble-api.open-meteo.com`) through `openmeteo.EnsembleCachingClient`, which spends from the same daily budget as the forecast ([ADR-0048](../architecture/adr/0048-open-meteo-cache-and-daily-call-cap.md), [ADR-0052](../architecture/adr/0052-ensemble-probabilities.md)).

## Entry points

| Entry point                  | Who can reach it             | Authn/authz                    | Note                                                                                                |
| ---------------------------- | ---------------------------- | ------------------------------ | --------------------------------------------------------------------------------------------------- |
| `GET /weather/probabilities` | Anyone who can reach the API | None (the API has no auth yet) | Two query numbers; each call can make a USGS, an OpenStreetMap and a 42-weighted-call ensemble call |

## Mitigations in place

- The same input checks as `GET /weather/forecast`: bad coordinates get 400 and points outside the US and Canada get 404 `not_covered`, both before any Open-Meteo call.
- Ensemble calls go only through the caching client: a point within about 1 km asked again within an hour reuses the answer, at most 100 points are cached, and a failed point waits a minute before a new call. The call spends from the shared daily cap and from the ensemble's own share, half of that cap; past either, the route answers 503 `daily_limit` and makes no ensemble call.
- The body read is capped at 32 MB, the same as the forecast. The request asks for 4 variables and 7 days, so a real answer is well under 1 MB.
- The response holds only numbers, dates and fixed strings; error bodies are fixed sentences and provider text goes only to the server log.

## Open risks

| ID        | Risk                                                                                                                                                                                                                                                                      | Severity                  | Status | Owner | Mitigation / next step                                                                                                                                                            |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------- | ------ | ----- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-89 | Anyone who can reach the API can spend Open-Meteo calls through this route too. A new point costs 42 weighted calls, so about 95 distinct points use up the ensemble's 4,000 share, and then this route answers 503 until midnight UTC. The forecast keeps the other half | medium (high once public) | open   | Andy  | Same as R-MEDI-86: keep the API private until it sits behind the portal's sign-in (R2); add a per-client rate limit before any public deploy (R3); refresh the cost once measured |
