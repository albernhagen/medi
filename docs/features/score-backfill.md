# Water forecast history backfill

Each saved point gets about 60 days of past water forecasts once, so the water factors (MEDI-336) have something to learn from before Medi's own daily records reach that far (MEDI-356, [ADR-0182](../architecture/adr/0182-previous-runs-backfill.md)).

One in, one out: this adds one Firestore collection, `forecastBackfill`, and replaces nothing. It is a one-off history that no other store holds. No page, route or setting is added.

## Product

No user-visible change. Pages never make a backfill call.

## How it works

- **When.** The `digest` command runs it after the emails and the measured water step, with its own 45 seconds, on every run.
- **Which points.** Every invited person's saved areas, rounded to 0.01 degrees (about 1 km). Areas that round to the same point share one history.
- **Once.** A point with a `forecastBackfill` document is done and never fetched again. A point with none is fetched: one Open-Meteo Previous Runs request with the point's elevation (the same lookup as the forecast), for the 62 UTC days ending yesterday, days ahead 1 to 6, for the forecast's 8 models. A point whose lookup, call or write fails, or whose answer has no whole day for any model, stays without a document, and a later run tries it again.
- **Cost.** About 21 weighted calls a point (21.3). It spends from its own share of the digest's daily Open-Meteo cap: 300 of 1,500 (`backfillCap` in `cmd/digest/backfill.go`). The share's count is kept in Firestore, `backfillOpenMeteoCalls/{YYYY-MM-DD}`, so all the morning's runs together stay under it, and each call also counts in the digest's own total. Page forecasts spend from the API's 8,000, which the backfill never touches. See [the call budget](open-meteo-call-budget.md).
- **Out of share.** The first refused call stops the backfill for the run. The points left are tried the next UTC day, in the same order, and the finished ones are skipped. About 13 points a day, so 60 points take about 5 days.
- **The water for a day.** Each model's hourly water summed over the UTC day. A day with any hour missing is null, never 0.

## The record

`forecastBackfill/{latitude × 100}_{longitude × 100}`, such as `3790_-10771`:

| Field                   | Meaning                                                                                                                                                       |
| ----------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `latitude`, `longitude` | The rounded point                                                                                                                                             |
| `elevationM`            | The elevation the forecasts were asked for                                                                                                                    |
| `from`, `to`            | The first and last UTC date                                                                                                                                   |
| `fetchedAt`             | When the past forecasts were fetched                                                                                                                          |
| `recordedAt`            | When the document was written                                                                                                                                 |
| `waterIn`               | By Open-Meteo model ID (such as `gfs_seamless`), then days ahead (`"1"` to `"6"`): a list of inches, one per date from `from` to `to`; null for a missing day |

A model or days ahead with no value on any date is left out.

## Running it

It runs inside the digest: `go run ./cmd/digest -project demo-medi` on the emulators (see `apps/api/CLAUDE.md`). The log line `water history backfill: ran` gives the counts: `points`, `already_done`, `filled`, `failed`, `left` and `share_used_up`.

## Architecture

- `apps/api/internal/digest/backfill` (domain): `Service.Run` picks the points, skips done ones, stops at the share, and `Daily` sums the hours. Ports: `Runs`, `Elevations`, `Store`. Tests: `backfill_test.go`.
- `apps/api/internal/digest/firestorebackfill`: the `Store` adapter. Tests: `firestorebackfill_test.go`.
- `apps/api/internal/providers/openmeteo/previous_runs.go`: `GetBackfillRuns` and `BudgetedBackfillRunsClient`.
- `apps/api/internal/digest/firestoreopenmeteo`: `NewBackfill`, the share's daily count.
- `apps/api/cmd/digest/backfill.go`: the step and its wiring; `backfill_test.go` checks the share, the resume and that only the digest command uses the backfill.

## Security

See [the security note](../security/score-backfill.md).
