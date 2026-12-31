# Security: header search box

Covers the web side of place search (MEDI-310, ADR-0128): `apps/web/app/search/` (the `/search` results page and the `/search/places` JSON route), `apps/web/app/shell/place-search.tsx` (also in the body of an Areas page with no areas, MEDI-666), `apps/web/app/shell/use-my-location.tsx` and `apps/web/lib/places-client.ts`. The API route behind it is in [place search](place-search.md).

## Entry points

In short:

- **Entry point:** Header search box (`GET /search/places`, `/search`, ADR-0128)
- **Who can reach it:** Anyone; the box shows only with a session cookie
- **Authn/authz:** The session cookie's token, sent to the API from the web server; no cookie answers 401 or redirects to sign-in with no API call
- **Note:** The browser's only data route; answers checked again and rendered as text; "Use my location" puts the position only in the forecast address (R-MEDI-310)

In detail:

| Entry point                                 | Who can reach it       | Authn/authz                                                                            | Note                                                                                      |
| ------------------------------------------- | ---------------------- | -------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------- |
| `GET /search/places?q=` (web server, JSON)  | Anyone                 | The session cookie's token, checked by the API; no cookie answers 401 with no API call | Free text in, collapsed and cut to 80 characters; under 2 characters answers no places    |
| `GET /search?q=` (web server, results page) | Anyone                 | Same; no cookie or a refused token redirects to `/sign-in`                             | A latitude and longitude pair redirects to `/forecast` built from the parsed numbers only |
| Browser position ("Use my location")        | The user's own browser | The browser's permission prompt                                                        | Read once per press; rounded to 4 decimals and put only in the forecast's address         |

## Mitigations in place

- The browser calls only Medi's web server; the API's address and the session token never reach it (ADR-0032, ADR-0128).
- The JSON route sends `Cache-Control: private, no-store` and no CORS headers, so another site can't read an answer. It only reads, so it needs no CSRF token.
- What comes back from the API is checked again on the web server and in the browser (`toPlaces`): at most 8 places, names and regions plain strings of at most 200 characters, coordinates in range. React renders them as text, never as HTML.
- Links a result opens are built with `URLSearchParams` from checked numbers and the name, always to `/forecast` on Medi's own site, so a place name can't change where a link goes.
- What the user typed is never logged: the web server logs only the API's HTTP status or "unexpected shape".
- The position is not stored, logged or sent anywhere but the forecast's address. Medi already treats a forecast address as the point the user asked about.

## Open risks

| ID         | Risk                                                                                                                                                                | Severity | Status | Owner | Mitigation / next step                                                                            |
| ---------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------------------------------------------- |
| R-MEDI-310 | Typing costs API calls: each pause of 300 ms sends one search, so a fast typist can spend part of their 60-a-minute limit on the box and see the rate-limit message | low      | open   | Andy  | Raise the delay or cache answers in the browser if logs show users hitting the limit from the box |
