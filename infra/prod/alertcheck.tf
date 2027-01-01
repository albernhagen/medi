# Looks for avalanche alerts to send every 30 minutes, day and night (MEDI-590, ADR-0337): the api image's
# alerts command as a Cloud Run job. It reads Firestore, sign-in accounts and the avalanche centers, and sends
# by email and phone. As with the digest, Terraform ignores the job's template and deploy-prod.yml ships its
# image and settings.

locals {
  alert_check_settings = {
    version        = 1
    serviceAccount = google_service_account.alert_check.email
    # The command stops itself after 4 minutes, then finishes the send it has claimed (20 seconds at most).
    timeout    = "285s"
    maxRetries = 0
    cpu        = "1"
    memory     = "512Mi"
    command    = "/app/alerts"
    args       = ["-project", var.project_id]
    env = {
      MEDI_AUTH_PROJECTID = var.project_id
      MEDI_APP_USERAGENT  = local.public_url
      MEDI_PUBLIC_URL     = local.public_url
      MEDI_DIGEST_FROM    = var.digest_from
    }
    # The Resend key has a value only once there is a sender (runbook step 12).
    secrets = merge({
      MEDI_PUSH_PRIVATEKEY = "${google_secret_manager_secret.this["medi-push-private-key"].secret_id}:latest"
      }, var.digest_from == "" ? {} : {
      MEDI_RESEND_APIKEY = "${google_secret_manager_secret.this["medi-resend-api-key"].secret_id}:latest"
    })
  }
}

resource "google_cloud_run_v2_job" "alert_check" {
  name                = "medi-alerts"
  location            = var.region
  deletion_protection = false

  # Used once, to make the job.
  template {
    parallelism = 1
    task_count  = 1

    template {
      service_account = local.alert_check_settings.serviceAccount
      timeout         = local.alert_check_settings.timeout
      max_retries     = local.alert_check_settings.maxRetries

      containers {
        image = local.placeholder_image
        resources {
          limits = {
            cpu    = local.alert_check_settings.cpu
            memory = local.alert_check_settings.memory
          }
        }
      }
    }
  }

  lifecycle {
    ignore_changes = [template, client, client_version]
  }

  depends_on = [
    google_secret_manager_secret_iam_member.reader,
    google_project_iam_member.firestore,
    google_project_iam_member.alert_check_reads_accounts,
  ]
}

resource "google_cloud_run_v2_job_iam_member" "scheduler_runs_alert_check" {
  name     = google_cloud_run_v2_job.alert_check.name
  location = google_cloud_run_v2_job.alert_check.location
  role     = "roles/run.invoker"
  member   = "serviceAccount:${google_service_account.scheduler.email}"
}

# At 10 and 40 past, not on the hour: the digest's runs start at 00, 15, 30 and 45 and save the forecasts that
# the phone's morning summary takes its snow from. It starts with the digest's schedule, because it needs the
# same sender and Resend key.
resource "google_cloud_scheduler_job" "alert_check" {
  count = var.digest_schedule_enabled ? 1 : 0

  name             = "medi-alerts"
  description      = "Looks for avalanche alerts to send"
  region           = var.region
  schedule         = "10,40 * * * *"
  time_zone        = "America/Denver"
  attempt_deadline = "60s"

  # No retry_config: Google's default is no retries (digest.tf says why 0 isn't written out).

  http_target {
    http_method = "POST"
    uri         = "https://run.googleapis.com/v2/${google_cloud_run_v2_job.alert_check.id}:run"
    oauth_token {
      service_account_email = google_service_account.scheduler.email
    }
  }

  depends_on = [google_cloud_run_v2_job_iam_member.scheduler_runs_alert_check]
}

locals {
  alert_check_runs = "resource.type = \"cloud_run_job\" AND resource.labels.job_name = \"${google_cloud_run_v2_job.alert_check.name}\" AND metric.type = \"run.googleapis.com/job/completed_execution_count\""
}

# One failed run is normal: the next one tries the same alerts again. 80 minutes hold at most 3 runs, so 3
# failures in them are 3 in a row. A job that never starts fails no run, so 2 hours without a good run send
# an email too (ADR-0358), also when the spending stop pauses the schedule. A gap only counts after a good
# run since the rule was made or last changed.
resource "google_monitoring_alert_policy" "alert_check" {
  count                 = var.digest_schedule_enabled ? 1 : 0
  display_name          = "Medi: avalanche alerts"
  combiner              = "OR"
  severity              = "ERROR"
  notification_channels = [google_monitoring_notification_channel.email.id]

  conditions {
    display_name = "3 runs in a row failed"
    condition_threshold {
      filter          = "${local.alert_check_runs} AND metric.labels.result = \"failed\""
      comparison      = "COMPARISON_GT"
      threshold_value = 2
      duration        = "0s"
      aggregations {
        alignment_period     = "4800s"
        per_series_aligner   = "ALIGN_SUM"
        cross_series_reducer = "REDUCE_SUM"
      }
      trigger {
        count = 1
      }
    }
  }

  conditions {
    display_name = "No run has succeeded for 2 hours"
    condition_absent {
      filter   = "${local.alert_check_runs} AND metric.labels.result = \"succeeded\""
      duration = "7200s"
      aggregations {
        alignment_period     = "300s"
        per_series_aligner   = "ALIGN_SUM"
        cross_series_reducer = "REDUCE_SUM"
      }
      trigger {
        count = 1
      }
    }
  }

  alert_strategy {
    auto_close = "86400s"
  }

  documentation {
    mime_type = "text/markdown"
    content   = "The check for avalanche alerts failed 3 times in a row, or no run has succeeded for 2 hours, so people may not hear of a warning. The spending stop also causes this email, because it pauses the check. What to do: docs/runbooks/alerts.md in the medi repo, \"Avalanche alerts\"."
  }
}
