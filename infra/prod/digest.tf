# The daily email: the api image's digest command as a Cloud Run job. It exists once digest_from is
# set (runbook step 12), and runs on a schedule only when digest_schedule_enabled is true.

locals {
  digest = local.deployed && var.digest_from != ""

  # Every 15 minutes from 05:30 to 07:30. Cron can't say that in one line. The command sends each
  # person at most one email a day, so later runs only send what an earlier run left out.
  digest_schedules = {
    first  = "30,45 5 * * *"
    middle = "*/15 6 * * *"
    last   = "0,15,30 7 * * *"
  }
}

resource "google_cloud_run_v2_job" "digest" {
  count               = local.digest ? 1 : 0
  name                = "medi-digest"
  location            = var.region
  deletion_protection = false

  template {
    parallelism = 1
    task_count  = 1

    template {
      service_account = google_service_account.digest.email
      # Under the 15 minutes between starts, so two runs never overlap.
      timeout     = "600s"
      max_retries = 0

      containers {
        image   = "${local.image_base}/api:${var.image_tag}"
        command = ["/app/digest"]
        args    = ["-project", var.project_id]

        resources {
          limits = {
            cpu    = "1"
            memory = "512Mi"
          }
        }

        dynamic "env" {
          for_each = {
            MEDI_AUTH_PROJECTID = var.project_id
            MEDI_APP_USERAGENT  = local.public_url
            MEDI_LOG_FORMAT     = "json"
            MEDI_PUBLIC_URL     = local.public_url
            MEDI_DIGEST_FROM    = var.digest_from
          }
          content {
            name  = env.key
            value = env.value
          }
        }
        dynamic "env" {
          for_each = {
            MEDI_ANTHROPIC_APIKEY = "medi-anthropic-api-key"
            MEDI_CAIC_OWNEREMAIL  = "medi-caic-owner-email"
            MEDI_RESEND_APIKEY    = "medi-resend-api-key"
          }
          content {
            name = env.key
            value_source {
              secret_key_ref {
                secret  = google_secret_manager_secret.this[env.value].secret_id
                version = "latest"
              }
            }
          }
        }
      }
    }
  }

  depends_on = [
    google_secret_manager_secret_iam_member.reader,
    google_project_iam_member.firestore,
    google_project_iam_member.digest_reads_accounts,
  ]
}

resource "google_cloud_run_v2_job_iam_member" "scheduler_runs_digest" {
  count    = local.digest ? 1 : 0
  name     = google_cloud_run_v2_job.digest[0].name
  location = google_cloud_run_v2_job.digest[0].location
  role     = "roles/run.invoker"
  member   = "serviceAccount:${google_service_account.scheduler.email}"
}

resource "google_cloud_scheduler_job" "digest" {
  for_each = local.digest && var.digest_schedule_enabled ? local.digest_schedules : {}

  name             = "medi-digest-${each.key}"
  description      = "Starts the daily digest job"
  region           = var.region
  schedule         = each.value
  time_zone        = "America/Denver"
  attempt_deadline = "60s"

  retry_config {
    retry_count = 0 # the next run is 15 minutes away
  }

  http_target {
    http_method = "POST"
    uri         = "https://run.googleapis.com/v2/${google_cloud_run_v2_job.digest[0].id}:run"
    oauth_token {
      service_account_email = google_service_account.scheduler.email
    }
  }

  depends_on = [google_cloud_run_v2_job_iam_member.scheduler_runs_digest]
}
