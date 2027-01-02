# Stores a transcript of Chris Tomer's newest forecast video and has Claude summarize it for each saved
# area's county (MEDI-420, MEDI-421, MEDI-408): the api image's videoforecast command as a Cloud Run job,
# started hourly in the morning. A run asks Gemini nothing when the newest video is already stored. The
# command sends at most 3 requests a day to Gemini and 24 to Claude. As with the digest, Terraform ignores the job's template and deploy-prod.yml ships its image and settings.

locals {
  video_forecast_settings = {
    version        = 1
    serviceAccount = google_service_account.video_forecast.email
    # The command stops itself after 9 and a half minutes.
    timeout    = "600s"
    maxRetries = 0
    cpu        = "1"
    memory     = "512Mi"
    command    = "/app/videoforecast"
    args       = ["-project", var.project_id]
    env = {
      MEDI_AUTH_PROJECTID = var.project_id
      MEDI_APP_USERAGENT  = local.public_url
      MEDI_LOG_FORMAT     = "json"
    }
    secrets = {
      MEDI_ANTHROPIC_APIKEY = "${google_secret_manager_secret.this["medi-anthropic-api-key"].secret_id}:latest"
      MEDI_GEMINI_APIKEY    = "${google_secret_manager_secret.this["medi-gemini-api-key"].secret_id}:latest"
      MEDI_YOUTUBE_APIKEY   = "${google_secret_manager_secret.this["medi-youtube-api-key"].secret_id}:latest"
    }
  }
}

resource "google_service_account" "video_forecast" {
  account_id   = "medi-video-forecast"
  display_name = "Runtime: video forecast job"
  depends_on   = [module.project_env]
}

# ── Keys ────────────────────────────────────────────────────────────────────
# YouTube: Terraform makes the key, so nobody handles it. It is in the state too, unlike the app's
# other secrets, because it can only read public YouTube data, for free.
resource "google_apikeys_key" "youtube" {
  name         = "medi-youtube-read"
  display_name = "Medi: reads the newest video on a YouTube channel"

  restrictions {
    api_targets {
      service = "youtube.googleapis.com"
    }
  }

  depends_on = [module.project_env]
}

resource "google_secret_manager_secret_version" "youtube" {
  secret      = google_secret_manager_secret.this["medi-youtube-api-key"].id
  secret_data = google_apikeys_key.youtube.key_string
}

# Gemini: the key is the GitHub secret GEMINI_API_KEY. Each deploy compares it with this secret and
# adds a version when it changed (deploy-gemini-key.sh), so a new key needs no command.
resource "google_secret_manager_secret_iam_member" "deployer_copies_gemini_key" {
  for_each  = toset(["roles/secretmanager.secretAccessor", "roles/secretmanager.secretVersionAdder"])
  secret_id = google_secret_manager_secret.this["medi-gemini-api-key"].id
  role      = each.value
  member    = "serviceAccount:${google_service_account.deployer.email}"
}

# ── The job and its schedule ────────────────────────────────────────────────

resource "google_cloud_run_v2_job" "video_forecast" {
  name                = "medi-video-forecast"
  location            = var.region
  deletion_protection = false

  # Used once, to make the job.
  template {
    parallelism = 1
    task_count  = 1

    template {
      service_account = local.video_forecast_settings.serviceAccount
      timeout         = local.video_forecast_settings.timeout
      max_retries     = local.video_forecast_settings.maxRetries

      containers {
        image = local.placeholder_image
        resources {
          limits = {
            cpu    = local.video_forecast_settings.cpu
            memory = local.video_forecast_settings.memory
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
  ]
}

resource "google_cloud_run_v2_job_iam_member" "scheduler_runs_video_forecast" {
  name     = google_cloud_run_v2_job.video_forecast.name
  location = google_cloud_run_v2_job.video_forecast.location
  role     = "roles/run.invoker"
  member   = "serviceAccount:${google_service_account.scheduler.email}"
}

# The 05:05 run comes before the first email at 05:30. The later ones find the day's new video. Claude requests are kept
# for that video until the last run is over: with another last hour, change lastRunOver in
# apps/api/internal/videosummary/budget.go too (a test there compares them).
resource "google_cloud_scheduler_job" "video_forecast" {
  name             = "medi-video-forecast"
  description      = "Looks for Chris Tomer's newest forecast video"
  region           = var.region
  schedule         = "5 5-14 * * *"
  time_zone        = "America/Denver"
  attempt_deadline = "60s"

  http_target {
    http_method = "POST"
    uri         = "https://run.googleapis.com/v2/${google_cloud_run_v2_job.video_forecast.id}:run"
    oauth_token {
      service_account_email = google_service_account.scheduler.email
    }
  }

  depends_on = [google_cloud_run_v2_job_iam_member.scheduler_runs_video_forecast]
}

# ── Alert ───────────────────────────────────────────────────────────────────

locals {
  video_forecast_runs = "resource.type = \"cloud_run_job\" AND resource.labels.job_name = \"${google_cloud_run_v2_job.video_forecast.name}\" AND metric.type = \"run.googleapis.com/job/completed_execution_count\""
}

# One failed run is normal: the next one tries again an hour later. After 3 failed Gemini requests the
# command stops trying for the day and later runs succeed, so 3 is also the most worth waiting for.
resource "google_monitoring_alert_policy" "video_forecast" {
  display_name          = "Medi: Chris Tomer's video"
  combiner              = "OR"
  severity              = "WARNING"
  notification_channels = [google_monitoring_notification_channel.email.id]

  conditions {
    display_name = "3 runs failed in 4 hours"
    condition_threshold {
      filter          = "${local.video_forecast_runs} AND metric.labels.result = \"failed\""
      comparison      = "COMPARISON_GT"
      threshold_value = 2
      duration        = "0s"
      aggregations {
        alignment_period     = "14400s"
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
    content   = "Medi couldn't store Chris Tomer's newest video, so its summary goes stale and is then hidden. What to do: docs/runbooks/alerts.md in the medi repo, \"Chris Tomer's video\"."
  }
}
