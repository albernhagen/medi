# MEDI-372: Can Alberta snow pillow stations be listed and read?

## Answer

**Not confirmed from the live feed.** The spike could not reach any Alberta host, so every claim about `rivers.alberta.ca` below is either from files already in this repo (named, and not re-checked) or marked unknown. Recommendation: show Alberta as not covered for now (see the end).

## What could not be reached

The build sandbox allows only a fixed list of hosts. Each request got `403 host is not on the allow list` from the proxy. Nothing was fetched from any of these:

- `rivers.alberta.ca` (the home page, `/WiskiLiveDataService/` and `/WiskiLiveDataService/Download`)
- `environment.alberta.ca`, `www.alberta.ca`, `open.alberta.ca`, `api.alberta.ca`, `aep.alberta.ca`

So no series ID, update rate, record length or terms page was read in this spike. Nothing here is a guess filling that gap.

## Evidence from the repo (not re-checked)

- `apps/api/internal/providers/absnow/data/README.md` (MEDI-494) says: "Alberta's own site gives only the last 5 days without a token." This is a claim by an earlier task. It matches the ticket's note that a series ID is needed per station and measurement, but this spike could not confirm it.
- `docs/architecture/adr/0174-bc-snow-stations.md` (lines 19 and 43) says Alberta's public route has "no station list or terms", so Alberta was left out of the nearby stations route.
- `apps/api/internal/providers/absnow/data/stations.csv` lists 16 Alberta snow pillow stations (Water Survey of Canada style IDs such as `05BB803` Sunshine Village), with name, latitude, longitude and elevation. These were picked from stations "whose current snow water the province publishes" (README). So a fixed list of stations exists. Live series IDs for them do not.
- `daily-water-mm.csv` holds daily snow water equivalent in mm for those 16 stations, from 1984-01-04 to July 2025 (14,840 rows). Source: CanSWE v8, [doi:10.5281/zenodo.19075529](https://doi.org/10.5281/zenodo.19075529), under the Open Government Licence - Canada, readings from Alberta Environment and Protected Areas. The README says 100 of 123,754 readings were blanked as sensor glitches.

## The four questions

| Question                                     | Finding                                                                                                                                                                                                                                            |
| -------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Can stations and series IDs be listed?       | Stations: yes, as a fixed list of 16 (above), found once. Series IDs: unknown. The service route for listing them was not reachable. The ticket and ADR-0174 say none exists.                                                                      |
| Which measurements, how often, how far back? | Live feed: unknown. The repo's history file covers daily snow water equivalent only (no precipitation), 1984 to July 2025. The README says the live site gives the last 5 days without a token; unverified.                                        |
| Terms or licence?                            | Live feed: none found, because the host was unreachable. The history file is Open Government Licence - Canada, which requires the attribution line "Contains information licensed under the Open Government Licence - Canada" and a source credit. |
| Attribution?                                 | Required for the history file (OGL-Canada). Unknown for the live feed.                                                                                                                                                                             |

## Options

1. **Score from the live feed.** Needs per-station series IDs, an unstated-terms feed, and (per the README) a token for more than 5 days. Cost: an adapter plus a terms check with Alberta. Blocked until the feed can be read.
2. **Score from the history file only.** Terms are clear. But it ends July 2025 and CanSWE adds a year each spring, so it gives a normal, not this season's snow. It cannot score current conditions.
3. **Show Alberta as not covered.** No cost. Matches today's behaviour (ADR-0174).

## Recommendation

**Show Alberta as not covered.** Reason: there is no verified way to read this season's snow, and no terms for the live feed. The history file stays useful as a past-years baseline.

No adapter follow-up ticket is opened, since the recommendation is not to use the feed. To change this, a person must:

1. Re-run this spike from a network that can reach `rivers.alberta.ca` (or add it to the sandbox allow list), reading the `Download` route and the site's terms page with a small sample only.
2. Ask Alberta for the terms and for a token. The ticket bars doing this without asking Andy first.

## Posting on the ticket

This build cannot post comments or open tickets. The summary of this PR carries the same findings for the ticket.
