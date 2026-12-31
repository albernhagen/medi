# Security: Alberta snow stations

Covers Alberta's stations behind `GET /snow/season` (MEDI-495, ADR-0188, see [snowpack normals](snowpack-normals.md)): `apps/api/internal/providers/absnow` (the adapter and its embedded data file) and `apps/api/internal/snowpack/abstations.go` (the domain rules), and the days the `digest` command saves (MEDI-496, [ADR-0204](../architecture/adr/0204-save-alberta-snow-water-each-day.md)): `apps/api/cmd/digest/snowwater.go`, `apps/api/internal/snowpack/saved.go` and its Firestore adapter `firestorestationwater`. The route, its sign-in and its rate limit are unchanged.

## Entry points

In short:

- **Entry point:** Alberta snow stations (`GET /snow/season`; ADR-0188)
- **Who can reach it:** Same as the Go API ([go-api.md](go-api.md))
- **Authn/authz:** Same as the Go API ([go-api.md](go-api.md))
- **Note:** For a point near Alberta only: calls `rivers.alberta.ca` for at most 5 of the 16 stations in the embedded data file, one JSON file a station, each at most once an hour, 1 MB cap, 20-second timeout, at most 600 calls a UTC day per process, over HTTPS without a key; redirects off HTTPS refused; the snow water column is found by name and every value checked as untrusted; past years come from the embedded CanSWE file, credited with the Government of Alberta in every answer (R-MEDI-495, R-MEDI-495-2); after the emails the `digest` command also reads each station's file, at most 20 calls and 30 seconds a run, and saves its days in Firestore `stationSnowWater`, which `firestore.rules` deny to clients (ADR-0204, R-MEDI-496)

In detail:

| Entry point                                           | Who can reach it                                     | Authn/authz                                                              | Note                                                                                                                        |
| ----------------------------------------------------- | ---------------------------------------------------- | ------------------------------------------------------------------------ | --------------------------------------------------------------------------------------------------------------------------- |
| Outbound calls to `rivers.alberta.ca`                 | Only the API process                                 | HTTPS, no credentials                                                    | `envdata_<id>_table.json`, one file a station: at most once an hour each, 1 MB body cap, 20-second timeout, 600 calls a day |
| Outbound calls to `rivers.alberta.ca` from the digest | Only the digest process                              | HTTPS, no credentials                                                    | The same file, client and checks: one call a station a run, at most 20 a run, 6 seconds each, 30 seconds in all             |
| Firestore `stationSnowWater`                          | The digest's service account writes, the API's reads | Service account token (emulator admin token locally); rules deny clients | No user data: station ids, days, water and times                                                                            |

## Mitigations in place

- The source is asked only for a point inside a box around Alberta (latitude 48.2 to 60.8, longitude -121.2 to -108.8), and at most 5 of its stations per answer. A US point makes no call there.
- Only the 16 stations in the embedded `stations.csv` are asked, and only when the id is two digits, two capital letters and three digits. Nothing from the caller goes into the URL: the id comes from the embedded list, never from the request.
- At most 600 calls a UTC day per API process. Over the cap the adapter makes no call until 00:00 UTC and logs it once a day; the Alberta source counts as failed and the other networks still answer.
- Each station's file is cached in memory per process for an hour, one call at a time per station; a failure is kept 1 minute, doubled for each further failure in a row up to 1 hour.
- A redirect off HTTPS is refused, and the client stops after 5 redirects. Every request sends Medi's User-Agent.
- Every value is untrusted. The file must name the station asked for and have exactly one `SW` column in mm, found by name, at a position from 1 to 50; it may have at most 5,000 rows. A time that does not parse, a row dated more than an hour after now, and a value that is null, not a number, below 0 or over 5,000 mm are skipped, never 0.
- The embedded data file is checked when first read: a known header, valid ids, no unknown columns, valid dates. Station names come from it, not from the feed; each station's link is the fixed rivers site.
- The digest saves only values that passed those checks, for today and the 5 days before it, so a bad file writes at most 6 documents a station. It writes nothing when it can't read the saved days first. The step runs after the emails and its failures are only logged.
- A document ID is built from the embedded station id and a parsed date, and checked before each call. The API reads the saved days with 5 seconds in all and answers without them when Firestore fails.
- The source's error text goes only to the server log; the caller sees `source_failed` when no other station answers.

## Open risks

| ID           | Risk                                                                                                                                                                                          | Severity | Status | Owner | Mitigation / next step                                                                                  |
| ------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ------------------------------------------------------------------------------------------------------- |
| R-MEDI-495   | The tests use a hand-written file in the live shape of 2026-12-30, because the build sandbox can't reach the source; a format change shows as a failed source, not as wrong numbers           | low      | open   | Andy  | After deploy, check Sunshine Village near Banff against the province's own page                         |
| R-MEDI-495-2 | Alberta calls its readings provisional and its terms of use for the rivers site were not checked by this build; the answer credits the Government of Alberta and says the data is provisional | low      | open   | Andy  | Read the rivers site's terms; change the credit or drop the source if they ask for something else       |
| R-MEDI-496   | The saved days are the only copy, and a wrong high reading the province later deletes stays saved, because a day is replaced only by a newer reading or a corrected value for the same one    | low      | open   | Andy  | Delete the station's document for that day; the next run saves it again if it is within the last 5 days |
