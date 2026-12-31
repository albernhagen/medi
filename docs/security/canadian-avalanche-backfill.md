# Security: Canadian avalanche backfill

Covers the part of the `digest` command that fills in the season's past Canadian avalanche forecasts (MEDI-680, [ADR-0286](../architecture/adr/0286-canadian-avalanche-backfill.md), [feature](../features/canadian-avalanche-backfill.md)). It adds no trust boundary: the same process already calls the same host and writes the same collection ([avalanche-history.md](avalanche-history.md)).

## Entry points

- **Entry point:** The backfill in the `digest` command's avalanche history step
- **Who can reach it:** Same as the `digest` command ([daily-digest.md](daily-digest.md))
- **Authn/authz:** Same as the `digest` command. Avalanche Canada needs no key
- **Note:** Calls `api.avalanche.ca` over HTTPS with a date and nothing else; writes `avalancheForecasts` and `avalancheBackfills`, which hold no user data and which `firestore.rules` deny to clients

## Mitigations in place

- **Untrusted answers.** Records go through the nightly run's own mapping: sanitised text and links, checked zone and center IDs. An answer with a forecast issued after the time asked for is refused whole.
- **Bounds.** 10 calls a run, a second apart, in at most a minute; 15 seconds and 8 MB a call. A 403 or 429 ends the run. The backfill doesn't start when the nightly call before it failed.
- **No rewriting.** Records are only created, so a past answer can't alter one the nightly run saved.

## Open risks

| ID         | Risk                                                                                                                                                                                                | Severity | Status | Owner | Mitigation / next step                                                                                                        |
| ---------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | -------- | ------ | ----- | ----------------------------------------------------------------------------------------------------------------------------- |
| R-MEDI-680 | The date option is undocumented, and the build sandbox could not reach the host, so the tests use an answer recorded without a date. If a day fails every time, the days after it are not filled in | low      | open   | Andy  | Check `avalanche backfill: ran` in the first prod run's log: `next_day` moves on and `stored` is above 0 by the November days |
