# Security: station history by day

Covers `snowpack.HistoryService` (MEDI-682, [ADR-0272](../architecture/adr/0272-station-history-by-day.md)): `apps/api/internal/snowpack/history.go`, the `TMAX` and `TMIN` elements in `apps/api/internal/providers/snotel`, and `DailySeason` in `apps/api/internal/providers/bcsnow`. It adds no host, credential or stored data.

## Entry points

`GET /history` calls the service, behind the sign-in and rate limit every route has ([area history](area-history.md)).

| Entry point                              | Who can reach it     | Authn/authz           | Note                                                                                             |
| ---------------------------------------- | -------------------- | --------------------- | ------------------------------------------------------------------------------------------------ |
| Outbound calls to `wcc.sc.egov.usda.gov` | Only the API process | HTTPS, no credentials | One data call a station, at most 3 an answer and 500 a UTC day; 15-second timeout, 1 MB body cap |
| Outbound calls to `www.env.gov.bc.ca`    | Only the API process | HTTPS, no credentials | Files the adapter already reads, under its cap ([British Columbia snow stations](bcsnow.md))     |
| Outbound calls to `rivers.alberta.ca`    | Only the API process | HTTPS, no credentials | One file a station, under the adapter's cap ([Alberta snow stations](absnow.md))                 |
| Reads of `stationSnowWater` in Firestore | Only the API process | The API's own access  | At most two queries and 367 documents a station and range, 5 seconds in all; no user data        |

## Mitigations in place

- Latitude and longitude are range-checked and `NaN` is refused. Both dates must parse as `YYYY-MM-DD`, be in order and cover at most 366 days. All of this happens before any call.
- No caller text goes into a URL: the dates sent are formatted again from the parsed ones, and the station's id comes from the station list and is checked by the client.
- Days after the station's today are never asked for.
- Values from outside are untrusted: a value that isn't a finite number, a depth or water below 0 and a temperature outside -76 to 122 °F are missing.
- Memory is bounded: 100 stations with at most 800 days each, about 15 MB. Callers that ask for the same station together share one fetch.

## Open risks

| ID           | Risk                                                                                                                                                                                                                | Severity | Status | Owner | Mitigation / next step                                                                |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------------------------------- |
| R-MEDI-682   | A signed-in client that sweeps stations or old seasons can use up the day's 500 SNOTEL calls, and history then fails for everyone until 00:00 UTC. The depth chart and the season chart don't count toward this cap | low      | open   | Andy  | The per-user rate limit slows it; raise the cap or add a per-user share if it happens |
| R-MEDI-682-2 | The high and low temperatures in the SNOTEL sample and British Columbia's season in the tests are made up in the live shape, because the build sandbox can't reach either source                                    | low      | open   | Andy  | Run the integration tests in `internal/snowpack` and `internal/providers/bcsnow` once |
