# The two Cloud Run services. They exist only once image_tag is set (runbook step 8), because
# Cloud Run needs an image. Both scale to zero and never past one instance.

locals {
  public_url = "https://${var.custom_domain}"
  deployed   = var.image_tag != ""
  # Real sign-in is on once Andy has made the OAuth client (runbook step 10).
  sign_in = var.google_client_id != "" && var.firebase_api_key != ""
}

resource "google_cloud_run_v2_service" "api" {
  count               = local.deployed ? 1 : 0
  name                = "medi-api"
  location            = var.region
  deletion_protection = false # nothing is stored here; the data is in Firestore

  # Reachable by URL, but IAM refuses everyone except the invoker below (ADR-0085).
  ingress              = "INGRESS_TRAFFIC_ALL"
  invoker_iam_disabled = false

  template {
    service_account                  = google_service_account.api.email
    timeout                          = "120s"
    max_instance_request_concurrency = 40

    # One instance: the Open-Meteo cap and the rate limit are counted in memory.
    scaling {
      min_instance_count = 0
      max_instance_count = 1
    }

    containers {
      image = "${local.image_base}/api:${var.image_tag}"

      ports {
        container_port = 8080
      }
      resources {
        limits = {
          cpu    = "1"
          memory = "512Mi"
        }
        cpu_idle          = true
        startup_cpu_boost = true
      }
      startup_probe {
        http_get {
          path = "/health"
        }
        period_seconds    = 5
        timeout_seconds   = 3
        failure_threshold = 12
      }

      env {
        name  = "MEDI_AUTH_PROJECTID"
        value = var.project_id
      }
      env {
        name  = "MEDI_APP_USERAGENT"
        value = local.public_url
      }
      env {
        name  = "MEDI_LOG_FORMAT"
        value = "json"
      }
      env {
        name = "MEDI_ANTHROPIC_APIKEY"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.this["medi-anthropic-api-key"].secret_id
            version = "latest"
          }
        }
      }
      env {
        name = "MEDI_CAIC_OWNEREMAIL"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.this["medi-caic-owner-email"].secret_id
            version = "latest"
          }
        }
      }
    }
  }

  depends_on = [
    google_secret_manager_secret_iam_member.reader,
    google_project_iam_member.firestore,
  ]
}

# The only invoker. Never allUsers or allAuthenticatedUsers.
resource "google_cloud_run_v2_service_iam_member" "web_invokes_api" {
  count    = local.deployed ? 1 : 0
  name     = google_cloud_run_v2_service.api[0].name
  location = google_cloud_run_v2_service.api[0].location
  role     = "roles/run.invoker"
  member   = "serviceAccount:${google_service_account.web.email}"
}

resource "google_cloud_run_v2_service" "web" {
  count               = local.deployed ? 1 : 0
  name                = "medi-web"
  location            = var.region
  deletion_protection = false

  # The only public entry point. The app itself checks sign-in.
  ingress              = "INGRESS_TRAFFIC_ALL"
  invoker_iam_disabled = true

  template {
    service_account                  = google_service_account.web.email
    timeout                          = "120s"
    max_instance_request_concurrency = 80

    scaling {
      min_instance_count = 0
      max_instance_count = 1
    }

    containers {
      image = "${local.image_base}/web:${var.image_tag}"

      ports {
        container_port = 3000
      }
      resources {
        limits = {
          cpu    = "1"
          memory = "512Mi"
        }
        cpu_idle          = true
        startup_cpu_boost = true
      }

      env {
        name  = "HOSTNAME" # Next.js listens on this address
        value = "0.0.0.0"
      }
      env {
        name  = "MEDI_PUBLIC_URL"
        value = local.public_url
      }
      env {
        name  = "MEDI_API_URL"
        value = google_cloud_run_v2_service.api[0].uri
      }
      env {
        name  = "MEDI_API_AUDIENCE"
        value = google_cloud_run_v2_service.api[0].uri
      }
      dynamic "env" {
        for_each = local.sign_in ? {
          MEDI_GOOGLE_CLIENTID = var.google_client_id
          MEDI_FIREBASE_APIKEY = var.firebase_api_key
        } : {}
        content {
          name  = env.key
          value = env.value
        }
      }
      dynamic "env" {
        for_each = local.sign_in ? ["medi-google-client-secret"] : []
        content {
          name = "MEDI_GOOGLE_CLIENTSECRET"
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

  depends_on = [google_secret_manager_secret_iam_member.reader]
}
