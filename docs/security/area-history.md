# Security: area history

Covers `GET /history` (MEDI-683, [ADR-0290](../architecture/adr/0290-area-history-route.md), [feature](../features/area-history.md)): `apps/api/cmd/api/history.go` and `apps/api/internal/history`. The zone outlines it reads are written by the digest command ([avalanche history](avalanche-history.md)).

## Entry points

| Entry point                                                                                                               | Who can reach it            | Authn/authz                                                                                          | Note                                                                                                                |
| ------------------------------------------------------------------------------------------------------------------------- | --------------------------- | ---------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------- |
| `GET /history`                                                                                                            | Invited, signed-in accounts | The sign-in check and the per-account rate limit every route has ([signed-in API](signed-in-api.md)) | A point and two dates; the same answer for everyone                                                                 |
| The area page's `history` parameter, and the server action `historyAction` (`apps/web/app/forecast/actions.ts`, MEDI-701) | Invited, signed-in accounts | The session's token goes with the call; without one the page goes to sign-in                         | The range must be one of three, and the web server works out the dates. An unknown time zone or point makes no call |
| Reads of `avalancheZoneTiles`, `avalancheForecasts`, `forecastRecords` and `summaryPoints` in Firestore                   | Only the API process        | The API's service account; `firestore.rules` deny every client                                       | Reads only, by ranges of document IDs                                                                               |
| Outbound calls to the snow station networks                                                                               | Only the API process        | As in [station history](station-history.md)                                                          | Cached there, under that service's caps. No avalanche center and no Open-Meteo is called                            |

`GET /areas/{id}/summary` reads the last 7 days through the same service, for the user's own saved area ([summary input](summary-input.md), [ADR-0308](../architecture/adr/0308-history-in-the-summary-input.md)).

## Mitigations in place

- The point is range-checked and `NaN` refused, the dates must parse and be in order, and the range is at most 250 days. All of this happens before any read.
- Document IDs are built from the rounded or whole-degree point, the parsed dates, and center and zone IDs that Medi stored. No other text from the caller goes into a query.
- The answer holds no user data. `forecastRecords` exist only for points someone saved, so a `weather` part tells a signed-in person that some account has saved a place within about 1 km ([R-MEDI-683-2](risks/R-MEDI-683-2.md)). `hasSummary` tells them on which days someone opened that area and a new summary was made. Neither says who.
- Texts from the centers are stored sanitised. Other names and codes are as the center gave them, so a page must escape them.
- An AI summary's text is never in the answer, and neither is Colorado's Regional Discussion, which only a few named accounts may read.
- The web app checks the whole answer before it shows any of it: a rating's number and word must agree, the days must follow each other, and a center's link must be http or https. It reads no bottom line, and shows names and the center's words as text, never as HTML.
- An error answer names no store, host or path. The log line has no point and no account.
- A request has 20 seconds, 8 reads at a time and 1 MB a query.

## Open risks

- [R-MEDI-683](risks/R-MEDI-683.md): one client can use up the day's reads for everyone.
- [R-MEDI-683-2](risks/R-MEDI-683-2.md): a signed-in person can learn where some account saved an area, and when it was opened.
- [R-MEDI-683-3](risks/R-MEDI-683-3.md): the Firestore queries are tested on a fake and, in CI, on the emulator, not on the real Firestore.
