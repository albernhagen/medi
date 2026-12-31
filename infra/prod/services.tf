# The two Cloud Run services. Both scale to zero and never past one instance.
#
# Terraform makes each service with a placeholder image, then ignores its template and traffic: only
# deploy-prod.yml ships an image or a revision (ADR-0110). Ignoring just the image isn't enough.
# Terraform sends the whole template with any update, so applying a plan made before a deploy would
# put the old image back. Change a setting in the locals below, never in a template.

locals {
  public_url        = "https://${var.custom_domain}"
  placeholder_image = "us-docker.pkg.dev/cloudrun/container/hello"
  # Real sign-in is on once Andy has made the OAuth client (runbook step 10).
  sign_in = var.google_client_id != "" && var.firebase_api_key != ""

  api_settings = {
    version        = 1
    serviceAccount = google_service_account.api.email
    timeout        = "120s"
    concurrency    = 40
    minInstances   = 0
    maxInstances   = 1 # the Open-Meteo cap and the rate limit are counted in memory
    cpu            = "1"
    memory         = "512Mi"
    cpuIdle        = true
    # The owner manages the invite list (ADR-0149). Left out of publicEnv, as the sender is.
    env = merge({
      MEDI_AUTH_PROJECTID = var.project_id
      MEDI_APP_USERAGENT  = local.public_url
      MEDI_LOG_FORMAT     = "json"
      MEDI_PUBLIC_URL     = local.public_url
      MEDI_OWNEREMAIL     = var.owner_email != "" ? var.owner_email : var.alert_email
      # Collects CAIC's avalanches (ADR-0318). It has nothing to do with who may see them. If collecting
      # ever moves to a job, that job must not get medi-caic-owner-email.
      MEDI_CAIC_COLLECT = "true"
    }, var.digest_from == "" ? {} : { MEDI_DIGEST_FROM = var.digest_from })
    # The Resend key, for welcome emails, has a value only once there is a sender (runbook step 12).
    secrets = merge({
      MEDI_ANTHROPIC_APIKEY = "${google_secret_manager_secret.this["medi-anthropic-api-key"].secret_id}:latest"
      MEDI_CAIC_OWNEREMAIL  = "${google_secret_manager_secret.this["medi-caic-owner-email"].secret_id}:latest"
      MEDI_PUSH_PRIVATEKEY  = "${google_secret_manager_secret.this["medi-push-private-key"].secret_id}:latest"
      }, var.digest_from == "" ? {} : {
      MEDI_RESEND_APIKEY = "${google_secret_manager_secret.this["medi-resend-api-key"].secret_id}:latest"
    })
    publicEnv = ["MEDI_APP_USERAGENT", "MEDI_CAIC_COLLECT", "MEDI_LOG_FORMAT", "MEDI_PUBLIC_URL"]
  }

  web_settings = {
    version        = 1
    serviceAccount = google_service_account.web.email
    timeout        = "120s"
    concurrency    = 80
    minInstances   = 0
    maxInstances   = 1
    cpu            = "1"
    memory         = "512Mi"
    cpuIdle        = true
    env = merge({
      HOSTNAME          = "0.0.0.0" # Next.js listens on this address
      MEDI_PUBLIC_URL   = local.public_url
      MEDI_API_URL      = google_cloud_run_v2_service.api.uri
      MEDI_API_AUDIENCE = google_cloud_run_v2_service.api.uri
      }, local.sign_in ? {
      MEDI_GOOGLE_CLIENTID = var.google_client_id
      MEDI_FIREBASE_APIKEY = var.firebase_api_key
    } : {})
    secrets = local.sign_in ? {
      MEDI_GOOGLE_CLIENTSECRET = "${google_secret_manager_secret.this["medi-google-client-secret"].secret_id}:latest"
    } : {}
    publicEnv = ["HOSTNAME", "MEDI_PUBLIC_URL"]
  }
}

resource "google_cloud_run_v2_service" "api" {
  name                = "medi-api"
  location            = var.region
  deletion_protection = false # nothing is stored here; the data is in Firestore

  # Reachable by URL, but IAM refuses everyone except the invoker below (ADR-0085).
  ingress              = "INGRESS_TRAFFIC_ALL"
  invoker_iam_disabled = false

  # Used once, to make the service. The port, startup probe and CPU boost stay as made here: a
  # deploy doesn't set them.
  template {
    service_account                  = local.api_settings.serviceAccount
    timeout                          = local.api_settings.timeout
    max_instance_request_concurrency = local.api_settings.concurrency

    scaling {
      min_instance_count = local.api_settings.minInstances
      max_instance_count = local.api_settings.maxInstances
    }

    containers {
      image = local.placeholder_image

      ports {
        container_port = 8080
      }
      resources {
        limits = {
          cpu    = local.api_settings.cpu
          memory = local.api_settings.memory
        }
        cpu_idle          = local.api_settings.cpuIdle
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
    }
  }

  lifecycle {
    ignore_changes = [template, traffic, client, client_version]
  }

  depends_on = [
    google_secret_manager_secret_iam_member.reader,
    google_project_iam_member.firestore,
  ]
}

# The only invoker. Never allUsers or allAuthenticatedUsers.
resource "google_cloud_run_v2_service_iam_member" "web_invokes_api" {
  name     = google_cloud_run_v2_service.api.name
  location = google_cloud_run_v2_service.api.location
  role     = "roles/run.invoker"
  member   = "serviceAccount:${google_service_account.web.email}"
}

resource "google_cloud_run_v2_service" "web" {
  name                = "medi-web"
  location            = var.region
  deletion_protection = false

  # The only public entry point. The app itself checks sign-in.
  ingress              = "INGRESS_TRAFFIC_ALL"
  invoker_iam_disabled = true

  # Used once, to make the service, as in the API above.
  template {
    service_account                  = local.web_settings.serviceAccount
    timeout                          = local.web_settings.timeout
    max_instance_request_concurrency = local.web_settings.concurrency

    scaling {
      min_instance_count = local.web_settings.minInstances
      max_instance_count = local.web_settings.maxInstances
    }

    containers {
      image = local.placeholder_image

      ports {
        container_port = 3000
      }
      resources {
        limits = {
          cpu    = local.web_settings.cpu
          memory = local.web_settings.memory
        }
        cpu_idle          = local.web_settings.cpuIdle
        startup_cpu_boost = true
      }
    }
  }

  lifecycle {
    # scaling and launch_stage: the spending stop sets them, and an apply for something else mustn't
    # quietly put the site back online.
    ignore_changes = [template, traffic, client, client_version, scaling, launch_stage]
  }

  depends_on = [google_secret_manager_secret_iam_member.reader]
}
