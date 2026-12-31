# US avalanche backfill

MEDI-679, [ADR-0320](../architecture/adr/0320-avalanche-history-backfill.md). Canada's is [separate](canadian-avalanche-backfill.md).

## Product

No user-visible change yet. The [avalanche history](avalanche-history.md) gets the US forecasts from October 1, 2026 to the day before the backfill began: the danger by elevation and the bottom line for every zone, and the avalanche problems for zones with a saved area. [`GET /history`](area-history.md) doesn't show these days yet, because they have no stored zone map.

One in, one out: this adds one small Firestore document for each US center and replaces nothing. No other store says which past weeks were asked for.

## How it works

The avalanche history step of the `digest` command runs it last, on every run of the morning. Nobody starts it by hand. It takes the centers whose newest forecasts the nightly part has just listed, one after the other:

1. It reads `avalancheBackfills/US_{center}` for the next day to ask for. With no document it starts at 2026-10-01 and fixes the last day: yesterday.
2. It lists the center's forecasts for 7 days and takes those valid on the 6 days from the next day on.
3. It leaves out each zone and day that has a record already, from the nightly run or an earlier backfill run.
4. For a forecast that covers a zone with a saved area, it reads the avalanche problems with one more call.
5. It creates the records, the problems on every zone the forecast covers, and saves the next day to ask for.

It stops after 40 calls or a minute. The next run, 15 minutes later, goes on at the same week. It lists that week again but reads no forecast it has stored.

- **A record without problems read** has `problemsSkipped: true`. Its empty `problems` means not known, not none. For such a day `GET /history` gives `problems: null`, and a count of days in a row stops there, as at a day with no forecast.
- **Zones with a saved area** are those whose outline holds a point that an invited person has saved. Colorado's map merges small areas, so there every zone on the merged zone's newest forecast counts.
- **An area saved later** doesn't add problems to weeks already filled in.
- **A center that fails** is logged, and the others go on. The next run asks for its week again.
- **A forecast whose problems can't be read** keeps its week open for 14 days from the first such failure in that week (`unreadSince` in the progress document). Then it is stored without them.
- **A 403 or 429** ends the run. So does a person whose saved areas can't be read.

## Checking it

The log line `avalanche backfill: ran` with `country=US` gives `finished`, `centers`, `centers_finished`, `centers_failed`, `weeks`, `stored`, `without_problems`, `already_stored`, `not_stored`, `products_failed`, `calls` and `cap_reached`. `avalanche backfill: a US center stopped early` names the center, the week and the reason.

With `-avalanche-samples` (local projects) it reads the recorded forecasts and calls no source. In the [made-up data](mock-data.md) stack, leave that flag out: the stand-in for avalanche.org then lists a made-up forecast for each zone and past day, up to 31 days a request.

## Architecture

- `apps/api/internal/avalanchehistory/usbackfill.go`: the rules, behind the nightly run's `US` port and `USBackfillStore` (the records and the progress).
- `internal/avalanchehistory/firestorehistory`: the progress documents and the `problemsSkipped` field.
- `cmd/digest/avalanchehistory.go`: runs it and reads the saved areas.

## Security

See [the security note](../security/avalanche-history-backfill.md).
