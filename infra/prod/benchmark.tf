# Records what every weather model and ensemble forecast for the benchmark sites in
# apps/api/config.yaml (MEDI-368, ADR-0279): the api image's benchmark command as a Cloud Run job, once
# a day. It calls Open-Meteo, at most 450 weighted calls a day counted in Firestore, and reads and writes
# Firestore. As with the digest, Terraform ignores the job's template and deploy-prod.yml ships its image
# and settings.

locals {
  benchmark_settings = {
    version        = 1
    serviceAccount = google_service_account.benchmark.email
    # The command starts no site after 4 minutes, and a site's two calls can take 30 seconds each.
    timeout = "360s"
    # A second try fetches only what the first one couldn't, within the same daily cap.
    maxRetries = 1
    cpu        = "1"
    memory     = "512Mi"
    command    = "/app/benchmark"
    args       = ["-project", var.project_id]
    env = {
      MEDI_APP_USERAGENT = local.public_url
    }
    secrets = {}
  }
}

resource "google_cloud_run_v2_job" "benchmark" {
  name                = "medi-benchmark"
  location            = var.region
  deletion_protection = false

  # Used once, to make the job.
  template {
    parallelism = 1
    task_count  = 1

    template {
      service_account = local.benchmark_settings.serviceAccount
      timeout         = local.benchmark_settings.timeout
      max_retries     = local.benchmark_settings.maxRetries

      containers {
        image = local.placeholder_image
        resources {
          limits = {
            cpu    = local.benchmark_settings.cpu
            memory = local.benchmark_settings.memory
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

resource "google_cloud_run_v2_job_iam_member" "scheduler_runs_benchmark" {
  name     = google_cloud_run_v2_job.benchmark.name
  location = google_cloud_run_v2_job.benchmark.location
  role     = "roles/run.invoker"
  member   = "serviceAccount:${google_service_account.scheduler.email}"
}

# After the digest's last run, which ends by 07:40, so the two don't meet Open-Meteo's limit per minute
# together.
resource "google_cloud_scheduler_job" "benchmark" {
  name             = "medi-benchmark"
  description      = "Records every model's forecast for the benchmark sites"
  region           = var.region
  schedule         = "20 8 * * *"
  time_zone        = "America/Denver"
  attempt_deadline = "60s"

  # No retry_config: Google's default is no retries (digest.tf says why 0 isn't written out).

  http_target {
    http_method = "POST"
    uri         = "https://run.googleapis.com/v2/${google_cloud_run_v2_job.benchmark.id}:run"
    oauth_token {
      service_account_email = google_service_account.scheduler.email
    }
  }

  depends_on = [google_cloud_run_v2_job_iam_member.scheduler_runs_benchmark]
}
