# Security: live forecast page

Covers `/forecast?latitude=…&longitude=…` (MEDI-88; the home page form that once led there was removed in MEDI-311, [ADR-0051](../architecture/adr/0051-live-forecast-point-in-the-address.md)): `apps/web/app/forecast/page.tsx`, `apps/web/app/forecast/load.ts`, `apps/web/app/@area/forecast/page.tsx` and `getWeatherForecast` in `apps/web/lib/medi-api-client.ts`.

## Entry points

| Entry point                           | Who can reach it                       | Authn/authz                                                                                   | Note                                                                                     |
| ------------------------------------- | -------------------------------------- | --------------------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- |
| `GET /forecast` with two query values | Anyone who can load the web portal     | None yet                                                                                      | Each value: first one only, cut to 64 characters, then checked as degrees                |
| Outbound call to `MEDI_API_URL`       | Only the Next.js server, after a check | The user's Firebase token; in prod also the web service's identity token (`signed-in-api.md`) | Only `GET /weather/forecast` with two numbers; 20-second timeout; one call per page view |

## Mitigations in place

- The browser never calls the API: the URL is a server-only environment variable, and the page and its header slot run on the server.
- Input must be a plain decimal in range; otherwise the form shows a message and the API is not called. The values go into the API URL with `URLSearchParams`.
- The API's JSON is untrusted. `toApiForecast` keeps only the fields the page shows and rejects the whole answer on any wrong type or length, so the page never draws half a forecast. The source and licence links must be `https:` URLs, so the footer can't carry a `javascript:` link. React escapes all text.
- An unknown time zone from the API falls back to UTC instead of throwing.
- Errors show fixed sentences. Server logs get only the HTTP status or error name, never the body.
- The last forecast opened (MEDI-645) is stored only in the browser's localStorage. The server sees it only as the ordinary `/forecast?…` address when it is opened. What is read back is checked again (degrees in range, the id's and elevation's formats), and the address built from it always starts `/forecast?`, so a changed value can't send the reader elsewhere.
- The page and its header share one call through React's `cache`, and the API caches each point for 3 hours, in memory and Firestore (ADR-0115), and caps Open-Meteo calls per day (ADR-0048).

## Open risks

| ID         | Risk                                                                                                                                                                                                                                                                  | Severity                  | Status   | Owner | Mitigation / next step                                                                                          |
| ---------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------- | -------- | ----- | --------------------------------------------------------------------------------------------------------------- |
| R-MEDI-88  | Anyone who can load the portal can request forecasts for many different points, each one a new Open-Meteo call through the API. A deployed portal without sign-in lets anyone use up the daily cap, which blocks every user                                           | medium (high once public) | open     | Andy  | Ship sign-in (R2) and a per-user rate limit (R3) before the portal is public; the API's daily cap bounds cost   |
| R-MEDI-645 | The browser keeps the last forecast opened, and signing out doesn't clear it. The next person to sign in on the same browser who presses Forecast sees that point, if it wasn't a saved area (another account's saved area is passed over when the areas can be read) | low                       | accepted | Andy  | It is one point, no name or account, and the browser's history holds it too. Clear the site's data to remove it |
