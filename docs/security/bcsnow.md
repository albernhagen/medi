# Security: British Columbia snow stations

Covers the British Columbia part of `GET /snow/stations` (MEDI-354, ADR-0174), its daily call cap (MEDI-371, ADR-0176), and its use by forecast scores and the digest job's measured water (MEDI-373, ADR-0178): `apps/api/internal/providers/bcsnow` (the adapter) and `apps/api/internal/snowpack/bcstations.go` (the domain rules). The route, its sign-in and its rate limit are unchanged ([snow stations](snow-stations.md)).

## Entry points

| Entry point                            | Who can reach it     | Authn/authz           | Note                                                                                                |
| -------------------------------------- | -------------------- | --------------------- | --------------------------------------------------------------------------------------------------- |
| Outbound calls to `www.env.gov.bc.ca`  | Only the API process | HTTPS, no credentials | `SW.csv`, `SD.csv`, `PC.csv`, `TA.csv`: each at most once an hour, 8 MB body cap, 20-second timeout |
| Outbound calls to `openmaps.gov.bc.ca` | Only the API process | HTTPS, no credentials | The station list (GeoJSON): at most once a day, 1 MB body cap, 20-second timeout                    |
| The same two hosts from the digest job | Only the digest job  | HTTPS, no credentials | `SW.csv`, `PC.csv` and the list, once a run, under the job's own client and cap (MEDI-373)          |

## Mitigations in place

- Forecast scores share the API's client, so they add no downloads or cap of their own. A station's id from the feed goes into a Firestore document ID (`BC:{id}_{date}`) only after the adapter's id check (3 to 10 capital letters or digits) and the store's own document ID check.
- The source is asked only for a point inside a box around British Columbia (latitude 47.9 to 60.5, longitude -139.6 to -113.5). A US point makes no call there.
- At most 300 calls a UTC day per API process go to both hosts together. Over the cap the adapter makes no call until 00:00 UTC, returns an error that says the cap was reached, and logs it once a day; the source shows `failed`.
- The data is under the Open Government Licence - British Columbia. Every answer that shows its stations carries the licence's attribution statement in `sources`.
- The URLs are fixed constants; nothing from the caller goes into them. A redirect off HTTPS is refused, and the client stops after 5 redirects.
- Each file and the station list are cached in memory per API process, one call at a time per file; a failure is kept 1 minute, doubled for each further failure in a row up to 1 hour, so a source down all day costs at most about 145 calls. However many users ask, the source sees at most 4 file requests an hour and 1 list request a day per process, plus retries after failures.
- Every value is untrusted. A CSV must start with `DATE(UTC)`; it may have at most 1,000 columns and 20,000 rows. A column whose header does not start with a station id (3 to 10 capital letters or digits) is skipped. A cell that is empty, not a number, or outside a plausible range (snow water 0 to 5,000 mm, depth 0 to 2,000 cm, precipitation 0 to 10,000 mm, temperature -60 to 50 °C) is missing, never 0. A reading dated more than an hour after now is ignored.
- The station list may have at most 2,000 stations. Only `STATUS` Active stations with a valid id and position are kept. Names are plain text with control characters removed, at most 100 characters; a client must show them as text, never as HTML. Each station's link is the fixed dataset page, never a URL from the feed.
- The source's error text goes only to the server log. The caller sees the source marked `failed` in `sources`, or `source_failed` when nothing came back.

## Open risks

| ID           | Risk                                                                                                                                                                                                    | Severity | Status | Owner | Mitigation / next step                                                                                   |
| ------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | -------------------------------------------------------------------------------------------------------- |
| R-MEDI-354   | The files grow one row an hour. At about 740 bytes a row the largest passes the 8 MB cap only after about 11,000 rows, more than a water year, but a wider file would fail sooner, as a `failed` source | low      | open   | Andy  | The cap error is logged; raise the cap if the log shows it                                               |
| R-MEDI-354-2 | The tests use hand-written samples in the live shape of 2026-12-29, because the build sandbox can't reach the source; a format change shows as a failed source or missing values, not as wrong numbers  | low      | open   | Andy  | Fetch the four files and the list once by hand and compare their first lines with `bcsnow/testdata`      |
| R-MEDI-371   | The daily cap is counted in memory per API process, so each instance and each restart gets 300 calls; a source that fails all day can see 300 calls per instance                                        | low      | open   | Andy  | Cloud Run's instance cap bounds the total; move the count to Firestore if the source ever states a limit |
| R-MEDI-373   | The digest job builds its own client each run, so its cap and cache start fresh each run; each run reads 2 files and the list about once each, since a failure is kept a minute                         | low      | open   | Andy  | The job runs a few times a morning; move the cap to Firestore if the source ever states a limit          |
