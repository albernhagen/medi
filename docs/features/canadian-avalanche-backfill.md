# Canadian avalanche backfill

MEDI-680, [ADR-0286](../architecture/adr/0286-canadian-avalanche-backfill.md).

## Product

No user-visible change yet. The [avalanche history](avalanche-history.md) gets Canada's forecasts from October 1, 2026 to the day before the backfill's first run, with danger by elevation and avalanche problems. No page reads the history yet.

One in, one out: this adds one Firestore document, `avalancheBackfills/CA`, and replaces nothing. No other store says which past days were asked for.

## How it works

The avalanche history step of the `digest` command runs it after saving the day's forecasts, on every run of the morning in which Avalanche Canada's forecasts could be read and it refused no call. Nobody starts it by hand.

1. It reads `avalancheBackfills/CA` for the next day to ask for. With no document it starts at 2026-10-01.
2. It asks Avalanche Canada once for every forecast valid at 20:00 UTC on that day.
3. It creates the records that don't exist yet, in the same shape as the nightly ones. An existing record is never changed.
4. It saves the next day, waits a second and goes on, for at most 10 days a run.

- **A day with no forecasts** is passed over.
- **A forecast that holds for several days** has one record, under its first day, as in the nightly record. `validUntil` says how long it holds.
- **A failure** ends the run at that day: an error from the source, a refusal (403 or 429), an answer for another date, a record that can't be stored, or the time limit of one minute. The next run asks for the same day again.
- **A forecast with no usable zone or issue time** is logged and left out.

## The progress document

`avalancheBackfills/CA`:

| Field       | Meaning                                                                           |
| ----------- | --------------------------------------------------------------------------------- |
| `nextDay`   | The next day to ask for, YYYY-MM-DD. After `lastDay`, the backfill is finished    |
| `lastDay`   | The last day to ask for: the day before the backfill's first run. It doesn't move |
| `updatedAt` | When Medi last wrote it                                                           |

## Checking it

The log line `avalanche backfill: ran` gives `finished`, `next_day`, `last_day`, `days`, `empty_days`, `stored`, `already_stored`, `not_stored` and `calls`. `avalanche backfill: stopped early` names the day and the reason.

With `-avalanche-samples` (local projects) it reads the recorded forecasts and calls no source.

## Architecture

- `apps/api/internal/avalanchehistory/backfill.go`: the rules, for any country, behind the ports `Past` (a day's forecasts) and `BackfillStore` (the records and the progress).
- `internal/avalanchehistory/sources`: `Canada.ForecastsOn`, over `GetForecastProductsAt` in `internal/providers/avcan`.
- `internal/avalanchehistory/firestorehistory`: the progress document.
- `cmd/digest/avalanchehistory.go`: runs it.

The [US backfill](avalanche-history-backfill.md) has its own rules and shares the records, the progress document and the call limits.

## Security

See [the security note](../security/canadian-avalanche-backfill.md).
