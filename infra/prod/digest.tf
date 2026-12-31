# The daily email: the api image's digest command as a Cloud Run job. It runs on a schedule only when
# digest_schedule_enabled is true (runbook step 12). As with the services, Terraform ignores its
# template and deploy-prod.yml ships its image and settings.

locals {
  digest_settings = {
    version        = 1
    serviceAccount = google_service_account.digest.email
    # Under the 15 minutes between starts, so two runs never overlap.
    timeout    = "600s"
    maxRetries = 0
    cpu        = "1"
    memory     = "512Mi"
    command    = "/app/digest"
    args       = ["-project", var.project_id]
    env = {
      MEDI_AUTH_PROJECTID = var.project_id
      MEDI_APP_USERAGENT  = local.public_url
      MEDI_LOG_FORMAT     = "json"
      MEDI_PUBLIC_URL     = local.public_url
      MEDI_DIGEST_FROM    = var.digest_from
      # The medi-alerts job looks for alerts all day (alertcheck.tf). In these settings, so that the digest
      # stops looking only once an apply has made that job.
      MEDI_DIGEST_ALERTS = "off"
    }
    # The Resend key has a value only once there is a sender (runbook step 12).
    secrets = merge({
      MEDI_ANTHROPIC_APIKEY = "${google_secret_manager_secret.this["medi-anthropic-api-key"].secret_id}:latest"
      MEDI_CAIC_OWNEREMAIL  = "${google_secret_manager_secret.this["medi-caic-owner-email"].secret_id}:latest"
      }, var.digest_from == "" ? {} : {
      MEDI_RESEND_APIKEY = "${google_secret_manager_secret.this["medi-resend-api-key"].secret_id}:latest"
    })
  }

  # Every 15 minutes from 05:30 to 07:30. Cron can't say that in one line. The command sends each
  # person at most one email a day, so later runs only send what an earlier run left out.
  digest_schedules = {
    first  = "30,45 5 * * *"
    middle = "*/15 6 * * *"
    last   = "0,15,30 7 * * *"
  }
}

resource "google_cloud_run_v2_job" "digest" {
  name                = "medi-digest"
  location            = var.region
  deletion_protection = false

  # Used once, to make the job.
  template {
    parallelism = 1
    task_count  = 1

    template {
      service_account = local.digest_settings.serviceAccount
      timeout         = local.digest_settings.timeout
      max_retries     = local.digest_settings.maxRetries

      containers {
        image = local.placeholder_image
        resources {
          limits = {
            cpu    = local.digest_settings.cpu
            memory = local.digest_settings.memory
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
    google_project_iam_member.digest_reads_accounts,
  ]
}

resource "google_cloud_run_v2_job_iam_member" "scheduler_runs_digest" {
  name     = google_cloud_run_v2_job.digest.name
  location = google_cloud_run_v2_job.digest.location
  role     = "roles/run.invoker"
  member   = "serviceAccount:${google_service_account.scheduler.email}"
}

resource "google_cloud_scheduler_job" "digest" {
  for_each = var.digest_schedule_enabled ? local.digest_schedules : {}

  name             = "medi-digest-${each.key}"
  description      = "Starts the daily digest job"
  region           = var.region
  schedule         = each.value
  time_zone        = "America/Denver"
  attempt_deadline = "60s"

  # No retry_config: Google's default is no retries, which is right with the next run 15 minutes away.
  # Writing 0 out shows as a change on every plan, because Google never returns it.

  http_target {
    http_method = "POST"
    uri         = "https://run.googleapis.com/v2/${google_cloud_run_v2_job.digest.id}:run"
    oauth_token {
      service_account_email = google_service_account.scheduler.email
    }
  }

  depends_on = [google_cloud_run_v2_job_iam_member.scheduler_runs_digest]
}
