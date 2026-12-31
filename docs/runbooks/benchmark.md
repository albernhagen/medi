# Runbook: the benchmark job

`medi-benchmark` writes down once a day, at 08:20 Denver time, what every weather model and ensemble forecast for a few fixed places ([what it records](../features/benchmark-sites.md)). Nobody sees its result in the app, and the rest of Medi works without it. No email follows a failed run yet.

In the [Google Cloud console](https://console.cloud.google.com), pick Medi's project first. The commands do the same as the clicks: run them in [Cloud Shell](https://console.cloud.google.com/?cloudshell=true) with the project picked.

## Run it by hand

[Cloud Run jobs](https://console.cloud.google.com/run/jobs), `medi-benchmark`, **Execute**. Or:

```sh
gcloud run jobs execute medi-benchmark --region us-central1 --wait
```

Running it twice does no harm. A place that already has today's complete record is skipped, at no cost. A missed day can be recorded until midnight at the place, never later.

**After a failed morning, check the log for the words "used up" first.** The job may spend 450 weighted Open-Meteo calls a UTC day, and each place costs 71.

- Not in the log: run it now.
- In the log: the day's calls are gone, and a run now makes no new call. The count starts again at midnight UTC, which is 17:00 in Denver (18:00 in summer). A run after that also uses up part of the next morning's calls. With one or two places missing, both runs fit. With more, the next morning's run can't record every place.

## Pause and resume the schedule

[Cloud Scheduler](https://console.cloud.google.com/cloudscheduler): select `medi-benchmark`, then **Pause** or **Resume**. Or:

```sh
gcloud scheduler jobs pause medi-benchmark --location us-central1
gcloud scheduler jobs resume medi-benchmark --location us-central1
```

Pausing doesn't stop a run that has started, and you can still run the job by hand. Every paused day is a gap in the records for good. A deploy doesn't change the schedule. After a Terraform apply, check that it is still paused.

The spending stop pauses this schedule too: [turn it back on](alerts.md#the-spending-stop) with the others.

## Read the logs

[Cloud Run jobs](https://console.cloud.google.com/run/jobs), `medi-benchmark`: **History** lists the runs, and each run has its logs. Or, for the last two days:

```sh
gcloud logging read 'resource.type="cloud_run_job" AND resource.labels.job_name="medi-benchmark"' \
  --freshness=2d --limit=50 --format='value(timestamp,textPayload)'
```

A good run ends with one line like this. After a failed run there are two, because it is tried once more right away:

```text
Benchmark forecasts: 4 sites, 4 written, 0 already recorded, 0 incomplete, 0 failed.
```

| Exit code | Meaning                                                                                                                                      |
| --------- | -------------------------------------------------------------------------------------------------------------------------------------------- |
| 0         | Every place has today's complete record.                                                                                                     |
| 1         | A place failed or its record is incomplete, or the run ran out of time. The lines above the last one name the place (`site=`) and the error. |
| 2         | A setting is wrong and nothing was done. The message names it. Fix it in `infra/prod/benchmark.tf` or `apps/api/config.yaml`, then merge.    |

"The site's forecasts are not all there" with names of ensembles means Open-Meteo's answer lacked them. The rest is stored. A run within 6 hours reuses the same answer, so try later that day.
