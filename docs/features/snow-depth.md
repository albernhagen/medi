# Measured snow depth from the nearest SNOTEL station

`GET /snow/depth?latitude=&longitude=` returns the last 30 days of snow depth measured at the nearest SNOTEL station (MEDI-191). SNOTEL is the USDA network of about 900 automatic snow stations in the mountains of the western US and Alaska. Medi's other routes show what weather models think is on the ground; this one shows what was measured. Nothing is replaced. The forecast page asks for it at a station's own place and draws it when the reader opens that station's row: [30-day depth chart](measured-snow-depth.md) (MEDI-192, MEDI-306).

## Product

- Signed-in callers only, like every route; no token answers 401.
- Latitude and longitude are required, -90 to 90 and -180 to 180. Otherwise 400.
- The station is the nearest active SNOTEL station that reports snow depth, at most 25 miles away in a straight line. If its 30 days have no reading at all, the next nearest is used, trying at most 3 stations. If none of them has a reading, the nearest comes back with every day `null`. A fallback station that fails to answer is skipped, not a 502.
- `station`: `id` (such as `713`), `triplet` (AWDB's full id, such as `713:CO:SNTL`), `name`, `elevation` in feet, `latitude`, `longitude`, `distance` in miles from the asked point (one decimal), and `url`, the station's page on the NRCS site (`https://wcc.sc.egov.usda.gov/nwcc/site?sitenum=713`).
- `days`: always 30 entries, oldest first, each `{date, depth}`, ending on the station's today. `depth` is inches, or `null` when there is no reading, never 0. A day the source skips is `null`; a value below 0 is dropped as `null`. Values are otherwise passed on unchanged: no smoothing or correction. Today is often not reported yet, so the last day is often `null`.
- `latest`: the newest day with a reading, or `null` when there is none.
- `units`: `{depth: "in", elevation: "ft", distance: "mi"}`. `source`: `{name: "USDA NRCS SNOTEL", url: "https://wcc.sc.egov.usda.gov/"}`. `fetchedAt`: when the days came from the source, in UTC.

## Answers

| Case                                        | Status | Body                                                                    |
| ------------------------------------------- | ------ | ----------------------------------------------------------------------- |
| A station within 25 miles                   | 200    | The fields above                                                        |
| Out-of-range or missing coordinates         | 400    | `{"error": "..."}`                                                      |
| No token                                    | 401    | `{"error": "sign in first", "code": "unauthenticated"}`                 |
| No station within 25 miles                  | 404    | `{"error": "...", "code": "no_station"}`; normal in Canada and the east |
| The source failed (list or nearest station) | 502    | `{"error": "the SNOTEL source failed", "code": "source_failed"}`        |

Checked against the live source on 2026-12-27: Red Mountain Pass (37.8989, -107.7128) gets station 713 at 0.5 miles; Snoqualmie (47.42, -121.41) gets 672 Olallie Meadows at 3.5 miles; Mount Washington NH has none within 1,500 miles.

## Architecture

- `apps/api/cmd/api/snowdepth.go` is the entry point: it parses the query, calls `snowpack.Service.GetSnowDepth` and maps the answer to the response.
- `apps/api/internal/snowpack` (domain) checks the coordinates, picks the stations by great-circle distance, builds the 30 days and caches both lookups. It owns the `Provider` port.
- The 30 days end on the station's today in the fixed UTC offset the source dates its values in (`dataTimeZone`, such as -8).
- **Caching**, in memory per API process, through `internal/ttlcache` (one call at a time per key): the station list for 24 hours, each station's days for 1 hour, keyed by station and end date, at most 1,000 entries. A failure is kept 1 minute. When a list refresh fails, the old list is served and retried after 10 minutes. The same point asked twice within an hour makes no new call.
- `apps/api/internal/providers/snotel` (adapter) calls the NRCS AWDB REST API at `https://wcc.sc.egov.usda.gov/awdbRestApi/services/v1`: `GET /stations?stationTriplets=*:*:SNTL&elements=SNWD&activeOnly=true` and `GET /data?stationTriplets=…&elements=SNWD&duration=DAILY&beginDate=…&endDate=…&periodRef=END`. No key. It sends the configured User-Agent, times out after 15 seconds, reads at most 8 MB of the list and 1 MB of a station's days, refuses a redirect off HTTPS and asks only for triplets that end in `:SNTL`.
- Tests: `go test ./internal/snowpack/ ./internal/providers/snotel/ ./cmd/api/` (fixtures in the live shape); `go test -tags integration ./internal/snowpack/ ./internal/providers/snotel/` makes real calls.
- Decision: [ADR-0077](../architecture/adr/0077-snotel-measured-snow-depth.md). Security: [snow depth](../security/snow-depth.md).
