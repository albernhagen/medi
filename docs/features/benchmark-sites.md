# Benchmark site forecasts

MEDI-367, [ADR-0237](../architecture/adr/0237-benchmark-site-forecasts.md). In prod: MEDI-368, [ADR-0279](../architecture/adr/0279-benchmark-cloud-run-job.md).

One in, one out: this adds one small store, the daily call total `benchmarkOpenMeteoCalls`, and one setting, the site list. Nothing goes: the API's and the digest's totals guard their own calls. The records use the existing `forecastRecords`.

## Product

No user-visible change. For four fixed places, Medi writes down once a day what every weather model and ensemble forecast, and keeps it for good. Models can then be scored over whole seasons against what the stations there measured.

| Site                  | Stations                                                 |
| --------------------- | -------------------------------------------------------- |
| Red Mountain Pass, CO | SNOTEL 713                                               |
| Alta, UT              | SNOTEL 1308 and 766                                      |
| Jackson Hole, WY      | SNOTEL 689, then 1082                                    |
| Rogers Pass, BC       | British Columbia snow station 2A34P (Rogers Pass, Lower) |

SNOTEL is the US network of automatic snow stations.

## The site list

`benchmark.sites` in `apps/api/config.yaml`, at most 6 sites. Each has an `id`, `name`, `latitude`, `longitude`, `elevationMeters`, `timeZone` and `stations`. A SNOTEL station's `id` is its triplet, such as `713:CO:SNTL`; `measuredWater` uses the same names. The command stops with exit code 2 when an entry is wrong, and names it.

Open-Meteo is asked for the point rounded to 0.01 degrees (about 1 km). The elevation changes snow, not water. The Jackson Hole point is halfway up the ski area at Teton Village. Changing a site's `id` starts a new series.

## Running it

From `apps/api`, with the Firestore emulator:

```sh
MEDI_APP_ENVIRONMENT=local FIRESTORE_EMULATOR_HOST=127.0.0.1:8081 go run ./cmd/benchmark -project demo-medi
```

It needs `MEDI_APP_USERAGENT`, and calls the real Open-Meteo. For each site it:

1. Looks for today's record, by the site's local date. A complete one means there is nothing to do.
2. Gets the 15-day forecast and the wind and temperature aloft its snow ratio needs ([ADR-0278](../architecture/adr/0278-fitted-fallback-snow-ratio.md)), then all five ensembles in one request. A saved answer under 3 hours old (6 for the ensembles), from the same local day, is used instead of a call.
3. Stores the record. If any of the five ensembles or the air aloft is missing, it stores what arrived with `complete: false` and logs what is missing. A later run that day tries again. For the first 6 hours that run reuses the saved answer, so an ensemble missing from the answer itself stays missing until then. A record with some ensembles is replaced only by a complete one.

Before each call it adds the call's weighted cost to the day's total in Firestore: 9 for a forecast, 2 for the air aloft, 60 for the ensembles, 284 for four sites. The cap is 450 a UTC day (`openMeteoCap` in `cmd/benchmark/main.go`). No call is made when the total can't be read or written. After the first call that would pass the cap, none is made until the next UTC day.

Exit codes: 0 when every site has today's complete record. 1 when a site failed or its record is incomplete; the log names it. 2 for a bad setting.

In prod it is the Cloud Run job `medi-benchmark`, which runs `/app/benchmark` from the API's image at 08:20 Denver time every day, whether or not anyone opens Medi. A failed run is tried once more right away. To run it by hand, pause it or read its logs: [runbook](../runbooks/benchmark.md).

## The record

`forecastRecords/benchmark_{site id}_{issue date}`, such as `benchmark_alta_2026-12-30`. It has no `expiresAt` and nothing deletes it.

| Field                                          | Meaning                                                                                          |
| ---------------------------------------------- | ------------------------------------------------------------------------------------------------ |
| `site`, `siteName`, `latitude`, `longitude`    | The site as configured that day                                                                  |
| `stations`                                     | Its stations, each a `network` and an `id`, the main one first                                   |
| `issueDate`, `timeZone`                        | The local date of the fetch, which is day 0, and the zone it is in                               |
| `fetchedAt`, `ensembleFetchedAt`, `recordedAt` | When Medi got each answer (the second is absent with no ensemble), and when it stored the record |
| `elevationM`                                   | The elevation the forecast was for                                                               |
| `complete`                                     | False when any of the five ensembles, or the air aloft the snow ratio needs, is missing          |
| `percentiles`                                  | What each percentile list holds, in order: 10, 25, 50, 75, 90                                    |
| `models.{model}`, such as `GfsSeamless`        | `waterIn`, `snowIn` and `snowRatio` by days ahead, `"0"` to `"14"`                               |
| `models.{ensemble}`, such as `GfsEnsemble`     | `waterPercentilesIn` and `snowPercentilesIn` by days ahead; `snowChance`, `gustChance`           |
| `models.All`                                   | The same for all ensembles together, each weighted equally. Absent when one is missing           |

- Water and snow are inches for the day, with the forecast page's snow method. `snowRatio` is the day's snow over the part of the water that fell as snow. A day with under 0.01 inches of snow water has none.
- The ensembles' numbers come from the raw members, not anchored to their parent model as on the forecast page ([ADR-0330](../architecture/adr/0330-ensemble-members-anchored-to-their-parent-model.md)), so each ensemble is scored on its own forecast. From the day MEDI-853 is deployed, snow in new records uses Medi's temperature split of rain and snow; `waterIn` and `waterPercentilesIn` are worked out as before.
- `snowChance` holds, by days ahead, the share of members (0 to 1) with at least 1, 6 and 12 inches of snow that day. `gustChance` holds the same for a highest gust of 30 and 50 mph; only the GFS and ECMWF ensembles send gusts.
- A day a model does not fully cover is absent, never 0. NBM and RRFS cover little or nothing in Canada, and most models stop before day 14.

## Architecture

- `apps/api/internal/benchmark` (domain): `Site` and `CheckSites` (`sites.go`), `Recorder.Run` and the `Forecasts` and `Store` ports (`record.go`). It imports none of Medi's packages.
- `internal/benchmark/sources`: the forecasts, over the Open-Meteo caching clients. The numbers come from `weather.DailyWaterAndSnow` and `weather.DailyEnsembles`.
- `internal/benchmark/firestorebenchmark`: the records.
- `internal/digest/firestoreopenmeteo` (`NewBenchmark`): the daily total.
- `infra/prod/benchmark.tf`: the Cloud Run job and its schedule. Each deploy points it at the new API image.
- `cmd/benchmark`: settings and wiring. Its tests run the whole command against a fake Firestore and a fake Open-Meteo.

These sites are not yet the ones `GET /forecast-scores/benchmark` scores ([benchmark scores](benchmark-scores.md)); that list is in code and holds Rogers Pass only.

## Security

See [benchmark site forecasts](../security/benchmark-sites.md).
