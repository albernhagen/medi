# Security: benchmark scores

Covers `GET /forecast-scores/benchmark` and the `/benchmark` page (MEDI-369, [ADR-0186](../architecture/adr/0186-benchmark-site-scores.md)). The sources behind it are those of [forecast scores](forecast-scores.md) and [British Columbia snow stations](bcsnow.md).

## Entry points

| Entry point                               | Who can reach it                                         | Authn/authz                                 | Note                                                                    |
| ----------------------------------------- | -------------------------------------------------------- | ------------------------------------------- | ----------------------------------------------------------------------- |
| `GET /forecast-scores/benchmark`          | A signed-in, invited user                                | The sign-in middleware (ADR-0062)           | No parameters; the sites are fixed in code. 401 without a valid sign-in |
| `/benchmark` (web page)                   | A signed-in user; no session goes to sign-in             | The session cookie's token, sent to the API | Server-rendered; the API decides access on every call                   |
| Outbound: SNOTEL (NRCS) `WTEQ` and `PREC` | The API, once per US benchmark station a day             | n/a (public, no key)                        | Only for a US site; none today                                          |
| Outbound: Open-Meteo Previous Runs        | The API, once per benchmark station a day (6-hour cache) | n/a (free tier, no key)                     | From the scores' existing tenth of the daily budget                     |

## Mitigations in place

- **No caller input.** The route reads nothing from the request but the sign-in. A caller can't make it score another point, so it can't be used to spend the budget on chosen places.
- **Bounded spend.** Each site goes through the same cached `forecastscore.Service` rules as a saved area: one Previous Runs request per station and day, from the scores' share of the budget; a failure is remembered for a minute. The British Columbia files come from the API's one shared client and its daily cap.
- **No user data.** The answer holds only public station data and scores. Errors are logged with the site's id, never a user's.
- **Untrusted answer on the page.** The web client checks every field: known statuses only, at most 50 sites and 60 scores a site, a station link that is https on its network's own host, a period of at most 60 days, and a correlation between -1 and 1. Anything else shows "didn't load".

## Open risks

| ID         | Risk                                                                                                                                              | Severity | Status | Owner | Mitigation / next step                                                                        |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | --------------------------------------------------------------------------------------------- |
| R-MEDI-369 | A station that is both a saved area's and a benchmark site's is fetched from Previous Runs by both caches, so twice as often, from the same share | low      | open   | Andy  | With one site this is at most 4 extra requests a day; share the forecasts cache if sites grow |
