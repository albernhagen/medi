# Avalanche history

MEDI-674, [ADR-0246](../architecture/adr/0246-save-avalanche-forecasts-each-night.md). The day's zone map: MEDI-683, [ADR-0290](../architecture/adr/0290-area-history-route.md).

## Product

No user-visible change yet. [`GET /history`](area-history.md) reads the records. Each morning Medi saves every zone's avalanche forecast as the center issued it, for the US and Canada. Until now only the newest forecast was held. The history starts on the first morning this ran. Two backfills fill in the earlier days from October 1, 2026: [Canada's](canadian-avalanche-backfill.md) and the [US one](avalanche-history-backfill.md).

## How it works

The step runs in the `digest` command after the emails and the other steps, in each of the morning's runs:

1. It asks Avalanche Canada once for every Canadian forecast and stores the new ones.
2. It reads the US centers from avalanche.org's map layer.
3. For each center it lists the forecasts of the last 7 days. It keeps the newest issue for each zone and valid day, for today and yesterday.
4. For each forecast with a record missing, it reads the avalanche problems once, then stores a record for every zone the forecast lists.
5. It stores the day's zone map once: the outline of every zone, from the map layer it already has and one more call to Avalanche Canada.
6. It runs Canada's [backfill](canadian-avalanche-backfill.md) for up to 10 past days.
7. It runs the [US backfill](avalanche-history-backfill.md) for up to 40 calls.

A record is never changed. A later issue for the same zone and day is stored beside it, so the last one for a day is the one with the latest `issuedAt`.

**The valid day** is the first day the forecast is for. Canada's forecasts name it. avalanche.org gives only times, so a forecast counts for the next day when it starts at 15:00 or later in the zone's time and still holds at noon the next day (Colorado's runs from 16:30 to 16:30). Else it counts for the day it starts, so a midday update stays on its own day. A forecast that runs for several days has one record, under its first day; `validUntil` says how long it holds.

## Architecture

A step of the `digest` command, not a new component. `internal/avalanchehistory` holds the rules behind three ports: `US` and `Canada`, with adapters in `sources` over the same avalanche.org and Avalanche Canada clients the live forecast uses, and `Store`, with the adapter `firestorehistory`. `internal/history` reads both collections through the same adapter.

## The record

`avalancheForecasts/{country}_{center}_{zone}_{valid day}_{issue time}`, such as `US_CAIC_2720_2026-12-07_20261206T233000Z`:

| Field                                 | Meaning                                                                                                                                                               |
| ------------------------------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `country`                             | `US` or `CA`                                                                                                                                                          |
| `centerId`, `centerName`              | The center                                                                                                                                                            |
| `zoneId`, `zoneName`                  | The zone as the forecast names it. Colorado's are its fixed small areas. Canada's change when Avalanche Canada regroups its areas; the name lists the areas           |
| `productId`                           | The source's ID for the forecast, the same for every zone it covers                                                                                                   |
| `validDay`, `timeZone`                | The first day it is for, in the zone's time zone                                                                                                                      |
| `issuedAt`, `validFrom`, `validUntil` | Its times. Canada gives no start, so `validFrom` is the issue time                                                                                                    |
| `sourceUrl`                           | The center's page                                                                                                                                                     |
| `danger`                              | One entry a day: 2 for the US, 3 for Canada. Each has `date`, `overall`, and `upper`, `middle` and `lower` (Canada's alpine, treeline and below treeline)             |
| `danger[].upper` and the others       | `level` is 1 to 5, or 0 for no rating. `given` is the source's own value, such as `2`, `-1`, `considerable` or `earlyseason`                                          |
| `danger[].overall`                    | The center's own overall level for the first day when it gives one, else the highest band's                                                                           |
| `problems`                            | Each has `type` (the source's code), `name`, `rank`, `likelihood`, `sizes` (smallest and largest) and `locations` (such as `north upper`). Canada's rank is the order |
| `problemsSkipped`                     | True when the US backfill stored the record without reading its problems, so `problems` is empty but not known. Absent otherwise                                      |
| `bottomLine`                          | The bottom line (US) or highlights (Canada), as sanitised HTML                                                                                                        |
| `recordedAt`                          | When Medi stored it                                                                                                                                                   |

## The day's zone map

`avalancheZoneTiles/{country}_{south}_{west}_{day}`, such as `US_37_-108_2026-12-07`, holds the zones inside one square degree: `zones` is JSON text, a list of `center`, `zone` (the IDs the records use) and `outline` (polygons of longitude and latitude), in the source's order. `day` is the UTC date of the run, which in the morning is the local date everywhere in North America. The recorded US map layer makes 125 tiles, the largest 31 KB. Like a record, a tile is only created, so the first run of the morning decides the day's map.

## Limits and failures

- At most 150 calls a run for both sources, 0.3 seconds apart, and 3 minutes. Canada's backfill has its own 10 calls and the US one its own 40, inside the 3 minutes.
- A center or forecast that can't be read is logged and skipped. The next run, 15 minutes later, tries again.
- A zone map that can't be read or stored is logged and tried again by the next run. A day left without one shows no avalanche forecast in `GET /history`, although its records are stored. That includes the past days the backfills fill in.
- A 403 or 429 stops the calls to that source for the run; the other source is still stored.
- Nothing here changes the emails, the digest's report or its exit code.

The log line `avalanche history: ran` gives the counts: `stored`, `already_stored`, `not_stored`, `centers_failed`, `products_failed`, `tiles_stored`, `maps_failed`, `sources_failed`, `sources_blocked`, `calls` and `cap_reached`.

## Running it locally

`go run ./cmd/digest -project demo-medi -avalanche-samples`, with the digest's usual settings ([runbook](../runbooks/local-dev.md)), stores 6 records and 23 zone map tiles from recorded answers and calls neither source for this step. Compose's `digest-cron` runs it this way. Without the flag the step calls both sources. A real project refuses the flag.

The samples and how to record them again are in `apps/api/internal/avalanchehistory/sources/samples/README.md`. The emulator test is `internal/avalanchehistory/emulator_integration_test.go`.
