# Security: location lookup

Covers the API's `GET /location/forecast-point` (MEDI-17). The web app no longer calls it: since MEDI-88 the home page form leads to the live forecast, whose risks are in [live-forecast.md](live-forecast.md).

## Entry points

| Entry point                    | Who can reach it                         | Authn/authz                  | Note                                                                                                            |
| ------------------------------ | ---------------------------------------- | ---------------------------- | --------------------------------------------------------------------------------------------------------------- |
| `GET /location/forecast-point` | Signed-in, invited users (since MEDI-95) | Firebase ID token (ADR-0062) | Two numbers, checked as degrees; a new point makes one USGS and one OpenStreetMap call, kept 30 days (MEDI-129) |

## Open risks

| ID        | Risk                                                                                                                                                                                                          | Severity | Status    | Owner | Mitigation / next step                                                                                                                                   |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | --------- | ----- | -------------------------------------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-17 | Anyone who can reach the API can call this route, and each call makes two uncached third-party calls (USGS, OpenStreetMap). A public API without sign-in lets anyone use up those quotas or get our IP banned | low      | mitigated | Andy  | 2026-12-28: sign-in (MEDI-95), a 30-day cache per point (MEDI-129) and a per-user limit (MEDI-199) shipped. Left: no daily cap on these two sources (R3) |
