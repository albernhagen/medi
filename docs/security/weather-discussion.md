# Security: weather discussion route

Covers `GET /weather/discussion` in the Go API (MEDI-87): `apps/api/cmd/api/discussion.go`, `apps/api/internal/weather/discussion.go` and `apps/api/internal/providers/nws`.

## Entry points

| Entry point                         | Who can reach it                              | Authn/authz                    | Note                                                                 |
| ----------------------------------- | --------------------------------------------- | ------------------------------ | -------------------------------------------------------------------- |
| `GET /weather/discussion`           | Anyone who can reach the API (local only now) | None (the API has no auth yet) | Two numbers in; at most two outbound calls, both cached              |
| Outbound calls to `api.weather.gov` | Only the API process                          | HTTPS, no credentials          | Point lookup and one office's text; 30-second timeout; 2 MB body cap |

## Mitigations in place

- Latitude and longitude are range-checked, and `NaN` is refused, before any outbound call.
- The office id comes from NWS and must be 3 or 4 letters before it goes into a URL.
- The office's name is read from the text, so it is untrusted too. The API accepts only letters, spaces and `. ' / -`, at most 60 characters; otherwise the name is empty and clients show the office id (MEDI-882).
- Caching bounds outbound calls: an office, or "not covered", is kept for a day per point (at most 1,000 points), a text for 15 minutes per office (at most 200), and a failure for 1 minute. Requests that arrive together share one lookup.
- The text is returned exactly as NWS sent it. It is untrusted plain text: a client must show it as text, never as HTML.
- A failure answers with one fixed message and code. The cause goes only to the server log, with at most 512 bytes of an error body.

## On the web page (MEDI-90)

The Next.js server calls the route and renders the text into `/forecast` (`apps/web/lib/medi-api-client.ts`, `apps/web/app/forecast/discussion.tsx`). The browser never calls the API.

- The answer is checked before use: an office id of 3 or 4 capital letters, a valid issue time, text of at most 200,000 characters, and a link that must be `https://forecast.weather.gov`. Anything else is shown as "didn't load".
- The text is rendered only as React text children, never as HTML, so markup in it is escaped. No `dangerouslySetInnerHTML`.
- One call per page view, with a 15-second timeout, made only when the typed point parses. React's `cache` shares it within a request.
- A table's sideways-scrolling box has no script; the sub nav (`forecast/area-nav.tsx`) only looks for the section's element, to scroll to it.

## Open risks

| ID        | Risk                                                                                                                                                                 | Severity                 | Status | Owner | Mitigation / next step                                         |
| --------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------ | ------ | ----- | -------------------------------------------------------------- |
| R-MEDI-87 | Each new point costs one NWS lookup, so a client that sends many different points sends NWS as many calls. NWS limits by address and User-Agent and could block Medi | low (medium once public) | open   | Andy  | Covered by R3's per-client rate limit before any public deploy |
