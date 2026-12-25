# Security: location lookup on the home page

Since MEDI-88 the home page form is a GET form to the live forecast; its risks are in [live-forecast.md](live-forecast.md), and the server action below is gone. This page covers the lookup as MEDI-17 built it ( [ADR-0032](../architecture/adr/0032-web-calls-api-from-the-server.md)): `apps/web/app/actions.ts`, `apps/web/lib/location-lookup.ts` and `apps/web/lib/medi-api-client.ts`.

## Entry points

| Entry point                                   | Who can reach it                       | Authn/authz                                    | Note                                                                      |
| --------------------------------------------- | -------------------------------------- | ---------------------------------------------- | ------------------------------------------------------------------------- |
| Server action `lookUpLocationAction` (a POST) | Anyone who can load the web portal     | None yet; Next.js checks `Origin` against host | Takes two form fields, each cut to 64 characters, then checked as degrees |
| Outbound call to `MEDI_API_URL`               | Only the Next.js server, after a check | None (the API has no auth yet)                 | Only `GET /location/forecast-point` with two numbers; 10-second timeout   |

## Mitigations in place

- The browser never calls the API: the URL lives in a server-only environment variable and the call runs in a server action.
- Input must be a plain decimal from -90 to 90 (latitude) and -180 to 180 (longitude); anything else gets a message and no API call. The values go into the URL with `URLSearchParams`, so they can't change the path or add parameters.
- The API's JSON is untrusted: only the fields the page shows are kept, numbers must be finite and text must be strings. React escapes all text it renders.
- Errors show one fixed sentence to the user. Server logs get only the HTTP status or error name, never the response body.

## Open risks

| ID        | Risk                                                                                                                                                                                                                      | Severity                  | Status | Owner | Mitigation / next step                                                                |
| --------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------- | ------ | ----- | ------------------------------------------------------------------------------------- |
| R-MEDI-17 | Anyone who can load the portal can make it call the API, and each call makes two uncached third-party calls (USGS, OpenStreetMap). A deployed portal without sign-in lets anyone use up those quotas or get our IP banned | medium (high once public) | open   | Andy  | Ship sign-in (R2) and the API's rate limit and cache (R3) before the portal is public |
