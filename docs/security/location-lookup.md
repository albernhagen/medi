# Security: location lookup

Covers the API's `GET /location/forecast-point` (MEDI-17). The web app no longer calls it: since MEDI-88 the home page form leads to the live forecast, whose risks are in [live-forecast.md](live-forecast.md).

## Entry points

| Entry point                    | Who can reach it             | Authn/authz                    | Note                                                                                 |
| ------------------------------ | ---------------------------- | ------------------------------ | ------------------------------------------------------------------------------------ |
| `GET /location/forecast-point` | Anyone who can reach the API | None (the API has no auth yet) | Two numbers, checked as degrees; each call makes one USGS and one OpenStreetMap call |

## Open risks

| ID        | Risk                                                                                                                                                                                                          | Severity                  | Status | Owner | Mitigation / next step                                                             |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------- | ------ | ----- | ---------------------------------------------------------------------------------- |
| R-MEDI-17 | Anyone who can reach the API can call this route, and each call makes two uncached third-party calls (USGS, OpenStreetMap). A public API without sign-in lets anyone use up those quotas or get our IP banned | medium (high once public) | open   | Andy  | Ship sign-in (R2) and the API's rate limit and cache (R3) before the API is public |
