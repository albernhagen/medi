# Keeps a daily record of what each weather model forecast for every saved area (MEDI-343, ADR-0167):
# the api image's forecastcheck command as a Cloud Run job. It reads and writes Firestore and calls
# nothing else. As with the digest, Terraform ignores the job's template and deploy-prod.yml ships its
# image and settings.

locals {
  forecast_check_settings = {
    version        = 1
    serviceAccount = google_service_account.forecast_check.email
    # The command stops itself after 4 minutes.
    timeout    = "300s"
    maxRetries = 0
    cpu        = "1"
    memory     = "512Mi"
    command    = "/app/forecastcheck"
    args       = ["-project", var.project_id]
    env        = {}
    secrets    = {}
  }
}

resource "google_cloud_run_v2_job" "forecast_check" {
  name                = "medi-forecast-check"
  location            = var.region
  deletion_protection = false

  # Used once, to make the job.
  template {
    parallelism = 1
    task_count  = 1

    template {
      service_account = local.forecast_check_settings.serviceAccount
      timeout         = local.forecast_check_settings.timeout
      max_retries     = local.forecast_check_settings.maxRetries

      containers {
        image = local.placeholder_image
        resources {
          limits = {
            cpu    = local.forecast_check_settings.cpu
            memory = local.forecast_check_settings.memory
          }
        }
      }
    }
  }

  lifecycle {
    ignore_changes = [template, client, client_version]
  }

  depends_on = [google_project_iam_member.firestore]
}

resource "google_cloud_run_v2_job_iam_member" "scheduler_runs_forecast_check" {
  name     = google_cloud_run_v2_job.forecast_check.name
  location = google_cloud_run_v2_job.forecast_check.location
  role     = "roles/run.invoker"
  member   = "serviceAccount:${google_service_account.scheduler.email}"
}

# After the digest's last run at 07:30, which has fetched and saved every emailed area's forecast.
resource "google_cloud_scheduler_job" "forecast_check" {
  name             = "medi-forecast-check"
  description      = "Records each model's forecast for every saved area"
  region           = var.region
  schedule         = "50 7 * * *"
  time_zone        = "America/Denver"
  attempt_deadline = "60s"

  http_target {
    http_method = "POST"
    uri         = "https://run.googleapis.com/v2/${google_cloud_run_v2_job.forecast_check.id}:run"
    oauth_token {
      service_account_email = google_service_account.scheduler.email
    }
  }

  depends_on = [google_cloud_run_v2_job_iam_member.scheduler_runs_forecast_check]
}

# A day this job misses can't be recorded later, and it runs once a day, so one failed run is worth an email.
resource "google_monitoring_alert_policy" "forecast_check" {
  display_name          = "Medi: forecast records"
  combiner              = "OR"
  severity              = "WARNING"
  notification_channels = [google_monitoring_notification_channel.email.id]

  conditions {
    display_name = "A run failed"
    condition_threshold {
      filter          = "resource.type = \"cloud_run_job\" AND resource.labels.job_name = \"${google_cloud_run_v2_job.forecast_check.name}\" AND metric.type = \"run.googleapis.com/job/completed_execution_count\" AND metric.labels.result = \"failed\""
      comparison      = "COMPARISON_GT"
      threshold_value = 0
      duration        = "0s"
      aggregations {
        alignment_period     = "3600s"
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
    content   = "Medi couldn't write down today's forecast for one or more saved areas. What to do: docs/runbooks/alerts.md in the medi repo, \"Forecast records\"."
  }
}
