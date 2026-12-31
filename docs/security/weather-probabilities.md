# Security: weather probabilities route

Covers `GET /weather/probabilities` in the Go API (MEDI-89): `apps/api/cmd/api/probabilities.go`. It reads the point from the location service and two ensemble requests from Open-Meteo's ensemble host (`ensemble-api.open-meteo.com`) through `openmeteo.EnsembleCachingClient`, which spends from the same daily budget as the forecast ([ADR-0048](../architecture/adr/0048-open-meteo-cache-and-daily-call-cap.md), [ADR-0052](../architecture/adr/0052-ensemble-probabilities.md), [ADR-0130](../architecture/adr/0130-five-ensembles-in-two-requests-for-14-days.md)).

## Entry points

| Entry point                  | Who can reach it             | Authn/authz                    | Note                                                                                                        |
| ---------------------------- | ---------------------------- | ------------------------------ | ----------------------------------------------------------------------------------------------------------- |
| `GET /weather/probabilities` | Anyone who can reach the API | None (the API has no auth yet) | Two query numbers; each call can make a USGS, an OpenStreetMap and two ensemble calls (45.2 weighted calls) |

## Mitigations in place

- The same input checks as `GET /weather/forecast`: bad coordinates get 400 and points outside the US and Canada get 404 `not_covered`, both before any Open-Meteo call.
- Ensemble calls go only through the caching client, each request with its own entry: a point within about 1 km asked again within 6 hours reuses the answer (from memory or Firestore, ADR-0115), at most 20 points are kept in memory, and a failed point waits a minute before a new call. The call spends from the shared daily cap and from the ensemble's own share, half of that cap; past either, the route answers 503 `daily_limit` and makes no ensemble call.
- The body read is capped at 32 MB, the same as the forecast. The larger request asks for 3 variables of 82 member columns for 14 days (about 83,000 numbers), so a real answer is about 0.5 MB.
- The response holds only numbers, dates and fixed strings; error bodies are fixed sentences and provider text goes only to the server log.
- The web portal (MEDI-91) calls the route from the Next.js server only, never from the browser (ADR-0032), with a 20-second timeout. `toApiProbabilities` (`apps/web/lib/medi-api-client.ts`) treats the answer as untrusted: it keeps only the numbers, dates and model names the page shows, checks each one's type, that percentiles are in order, that chances are 0 to 100, and that no answer has more than 384 hours. Anything else is "unavailable" and the page keeps its models view. Model names render as React text, never as HTML.
- The route also reads the point's full forecast for its snow ratios ([ADR-0109](../architecture/adr/0109-snow-depth-from-model-water-and-snow-ratio.md)), through the weather service and the shared forecast cache, only after the ensemble answers. The page has just asked for that forecast, so this is normally free; for an uncached point it adds the forecast's three calls (10.1 weighted calls) from the same budget. A failed forecast never fails the route: it answers with a ratio of 12.
- A page view makes one more API call than before. The API's hourly cache and shared daily cap bound what that costs in Open-Meteo calls (R-MEDI-89 still applies).

## Open risks

| ID        | Risk                                                                                                                                                                                                                                                                                       | Severity                  | Status | Owner | Mitigation / next step                                                                                                                                                            |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ | ------------------------- | ------ | ----- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-89 | Anyone who can reach the API can spend Open-Meteo calls through this route too. A new point costs 45.2 weighted calls (two requests), so about 88 distinct points use up the ensemble's 4,000 share, and then this route answers 503 until midnight UTC. The forecast keeps the other half | medium (high once public) | open   | Andy  | Same as R-MEDI-86: keep the API private until it sits behind the portal's sign-in (R2); add a per-client rate limit before any public deploy (R3); refresh the cost once measured |
