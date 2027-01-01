# NWS forecast discussion for a point

`GET /weather/discussion?latitude=&longitude=` returns the National Weather Service (NWS) Area Forecast Discussion for the office that covers a US point (MEDI-87). Forecasters write one for each region several times a day.

## Product

- Latitude and longitude are checked as in `GET /location/forecast-point`: both required, -90 to 90 and -180 to 180. Otherwise 400.
- A 200 answer has `officeId` (such as `GJT`), `officeName` (such as `Grand Junction`, empty when unknown), `productName`, `issuedAt`, `text` and `url`.
- `text` is the whole product exactly as NWS sends it, with its line breaks and spacing. The web page needs them to tell small tables from paragraphs. Nothing is trimmed, wrapped or escaped beyond JSON's own escaping.
- `officeName` comes from the text's own heading, "National Weather Service Grand Junction CO", without the state (MEDI-882). It costs no extra request, and Medi keeps no list of offices. Two offices in different states can share a name, such as Charleston; `officeId` tells them apart.
- `url` is `https://forecast.weather.gov/product.php?site=<office>&issuedby=<office>&product=AFD`.
- Splitting the text into sections is not done here.

## Answers

| Case                                                              | Status | Body                                                                          |
| ----------------------------------------------------------------- | ------ | ----------------------------------------------------------------------------- |
| The discussion                                                    | 200    | The fields above                                                              |
| Out-of-range or missing coordinates                               | 400    | `{"error": "..."}`                                                            |
| NWS does not cover the point (Canada, elsewhere): NWS answers 404 | 404    | `{"error": "...", "code": "not_covered"}`                                     |
| NWS failed, timed out or sent something unusable                  | 502    | `{"error": "the forecast discussion source failed", "code": "source_failed"}` |

`not_covered` is the same code `GET /location/forecast-point` uses for a point outside the US and Canada (MEDI-72), so a client handles both alike. A Canadian point is covered by Medi but not by this source: [`GET /weather/town-forecast`](town-forecast.md) answers for it instead.

## Architecture

- `apps/api/cmd/api/discussion.go` is the entry point: it parses the query, calls `weather.Service.GetForecastDiscussion` and maps the result and errors.
- `apps/api/internal/weather/discussion.go` (domain) validates the coordinates, finds the office (`cwa` from NWS's point answer), fetches its latest text, reads the office's name from the heading above the first section (`officeName`), builds the link, and turns NWS's 404 (`nws.ErrNotFound`) into `weather.ErrNotCovered`. The office id must be 3 or 4 letters before it goes into a URL.
- Caching, in memory per API process, each bounded: point to office for 24 hours (1000 points, key rounded to 4 decimals as NWS does); office to text for 15 minutes (200 offices). "Not covered" is kept as long as an office is; a failure is kept for 1 minute. Two points in the same office share one text fetch, and requests that arrive together share one lookup (`internal/ttlcache`).
- `apps/api/internal/providers/nws` (adapter) now returns `ErrNotFound` on a 404, reads at most 2 MB of a response and 512 bytes of an error body.
- Security: [weather discussion](../security/weather-discussion.md).
