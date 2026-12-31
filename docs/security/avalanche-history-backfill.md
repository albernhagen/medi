# Security: US avalanche backfill

Covers the part of the `digest` command that fills in the season's past US avalanche forecasts (MEDI-679, [ADR-0320](../architecture/adr/0320-avalanche-history-backfill.md), [feature](../features/avalanche-history-backfill.md)). It adds no trust boundary: the same process already calls the same host, reads the saved areas and writes the same collections ([avalanche-history.md](avalanche-history.md)).

## Entry points

- **Entry point:** The US backfill in the `digest` command's avalanche history step
- **Who can reach it:** Same as the `digest` command ([daily-digest.md](daily-digest.md))
- **Authn/authz:** Same as the `digest` command. avalanche.org needs no key
- **Note:** Calls `api.avalanche.org` over HTTPS with a center, dates and forecast IDs; writes `avalancheForecasts` and `avalancheBackfills`, which `firestore.rules` deny to clients

## Mitigations in place

- **Saved areas stay private.** The points are compared with zone outlines in memory and never sent or logged. A stored record shows only that its problems were read, so the documents hint at which zones have a saved area. Clients can't read them. `GET /history` gives `problems: null` for a day stored without them, so a signed-in person could learn that no invited person had a saved area in that zone at the time. It names no person or point, and shows only on days with a stored zone map, so on few backfilled days.
- **Untrusted answers.** Records go through the nightly run's own mapping: sanitised text and links, checked zone and center IDs, a product ID that must be a number.
- **Bounds.** 40 calls a run, half a second apart, in at most a minute; 15 seconds a call; 8 MB for a list, 2 MB for one forecast. A 403 or 429 ends the run.
- **No rewriting.** Records are only created, and a zone and day that has one is skipped, so a past answer can't alter or hide what the nightly run saved.

## Open risks

- [R-MEDI-679](risks/R-MEDI-679.md): the feed's past answers were not seen by the build.
