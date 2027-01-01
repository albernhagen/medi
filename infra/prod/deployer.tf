# Who deploys (ADR-0110): GitHub Actions, as medi-deploy, with a short-lived token and no key. Only
# deploy-prod.yml on main of this one repo can become it. It can't change IAM or run Terraform. It
# can't read the app's secrets (but the Gemini key, which it copies) or database, but it can run any
# image as the accounts that do, so guard it like them (R-MEDI-DEPLOY).

resource "google_iam_workload_identity_pool" "github" {
  workload_identity_pool_id = "github"
  display_name              = "GitHub Actions"
  description               = "Deploys from ${var.github_repository} only"
  depends_on                = [module.project_env]
}

resource "google_iam_workload_identity_pool_provider" "github" {
  workload_identity_pool_id          = google_iam_workload_identity_pool.github.workload_identity_pool_id
  workload_identity_pool_provider_id = "github-actions"
  display_name                       = "GitHub Actions OIDC"

  attribute_mapping = {
    "google.subject"         = "assertion.sub"
    "attribute.workflow_ref" = "assertion.workflow_ref"
    # Both at once, so neither another workflow nor a job without the approval can apply (applier.tf).
    "attribute.applies" = "assertion.sub == 'repo:${var.github_repository}:environment:apply' && assertion.workflow_ref == '${local.apply_workflow}' ? 'yes' : 'no'"
    # The same for the practice restore (restore-practice.tf).
    "attribute.restores" = "assertion.sub == 'repo:${var.github_repository}:environment:apply' && assertion.workflow_ref == '${local.restore_workflow}' ? 'yes' : 'no'"
  }

  # The ID pins it against a deleted and re-created repo of the same name.
  attribute_condition = "assertion.repository == '${var.github_repository}' && assertion.repository_id == '${var.github_repository_id}'"

  oidc {
    issuer_uri = "https://token.actions.githubusercontent.com"
  }
}

resource "google_service_account" "deployer" {
  account_id   = "medi-deploy"
  display_name = "Deploys from GitHub Actions"
  depends_on   = [module.project_env]
}

# workflow_ref names the file and the ref it runs on, so a PR, another branch or another workflow
# gets nothing.
resource "google_service_account_iam_member" "deployer_wif" {
  service_account_id = google_service_account.deployer.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "principalSet://iam.googleapis.com/${google_iam_workload_identity_pool.github.name}/attribute.workflow_ref/${var.github_repository}/.github/workflows/deploy-prod.yml@refs/heads/main"
}

resource "google_artifact_registry_repository_iam_member" "deployer_push" {
  location   = google_artifact_registry_repository.images.location
  repository = google_artifact_registry_repository.images.repository_id
  role       = "roles/artifactregistry.writer"
  member     = "serviceAccount:${google_service_account.deployer.email}"
}

resource "google_cloud_run_v2_service_iam_member" "deployer" {
  for_each = {
    api = google_cloud_run_v2_service.api
    web = google_cloud_run_v2_service.web
  }
  name     = each.value.name
  location = each.value.location
  role     = "roles/run.developer"
  member   = "serviceAccount:${google_service_account.deployer.email}"
}

resource "google_cloud_run_v2_job_iam_member" "deployer" {
  name     = google_cloud_run_v2_job.digest.name
  location = google_cloud_run_v2_job.digest.location
  role     = "roles/run.developer"
  member   = "serviceAccount:${google_service_account.deployer.email}"
}

resource "google_cloud_run_v2_job_iam_member" "deployer_video_forecast" {
  name     = google_cloud_run_v2_job.video_forecast.name
  location = google_cloud_run_v2_job.video_forecast.location
  role     = "roles/run.developer"
  member   = "serviceAccount:${google_service_account.deployer.email}"
}

resource "google_cloud_run_v2_job_iam_member" "deployer_forecast_check" {
  name     = google_cloud_run_v2_job.forecast_check.name
  location = google_cloud_run_v2_job.forecast_check.location
  role     = "roles/run.developer"
  member   = "serviceAccount:${google_service_account.deployer.email}"
}

resource "google_cloud_run_v2_job_iam_member" "deployer_benchmark" {
  name     = google_cloud_run_v2_job.benchmark.name
  location = google_cloud_run_v2_job.benchmark.location
  role     = "roles/run.developer"
  member   = "serviceAccount:${google_service_account.deployer.email}"
}

resource "google_cloud_run_v2_job_iam_member" "deployer_alert_check" {
  name     = google_cloud_run_v2_job.alert_check.name
  location = google_cloud_run_v2_job.alert_check.location
  role     = "roles/run.developer"
  member   = "serviceAccount:${google_service_account.deployer.email}"
}

# Cloud Run asks for this on the account each revision runs as. Only these.
resource "google_service_account_iam_member" "deployer_acts_as" {
  for_each = {
    api            = google_service_account.api.name
    web            = google_service_account.web.name
    digest         = google_service_account.digest.name
    video-forecast = google_service_account.video_forecast.name
    forecast-check = google_service_account.forecast_check.name
    benchmark      = google_service_account.benchmark.name
    alert-check    = google_service_account.alert_check.name
  }
  service_account_id = each.value
  role               = "roles/iam.serviceAccountUser"
  member             = "serviceAccount:${google_service_account.deployer.email}"
}

# After a deploy it watches the new revisions' error counts and goes back if they jump
# (watch-release.sh). Metrics have no narrower grant than the project; read only.
resource "google_project_iam_member" "deployer_reads_metrics" {
  project = var.project_id
  role    = "roles/monitoring.viewer"
  member  = "serviceAccount:${google_service_account.deployer.email}"
}

# deploy-push-key.sh makes the key that signs phone notifications when it has no version yet (ADR-0283).
# These two see that a version exists and add one. Neither can read a value.
resource "google_secret_manager_secret_iam_member" "deployer_makes_push_key" {
  for_each  = toset(["roles/secretmanager.viewer", "roles/secretmanager.secretVersionAdder"])
  secret_id = google_secret_manager_secret.this["medi-push-private-key"].id
  role      = each.value
  member    = "serviceAccount:${google_service_account.deployer.email}"
}

# ── Runtime settings ────────────────────────────────────────────────────────
# Terraform owns these settings but never the running revision: it writes them here, and each deploy
# ships them together with its image. The format is cloud-run-safe-deploy's (andy-intelligence).
# After changing one: apply, then `gh workflow run deploy-prod.yml`.
# A secret because the digest's sender address is in it and the repo's job logs are public. App
# secrets appear by name only.

locals {
  runtime_settings = {
    medi-api            = local.api_settings
    medi-web            = local.web_settings
    medi-digest         = local.digest_settings
    medi-video-forecast = local.video_forecast_settings
    medi-forecast-check = local.forecast_check_settings
    medi-benchmark      = local.benchmark_settings
    medi-alerts         = local.alert_check_settings
  }
}

resource "google_secret_manager_secret" "runtime_settings" {
  for_each  = local.runtime_settings
  secret_id = "${each.key}-runtime-settings"

  replication {
    auto {}
  }

  depends_on = [module.project_env]
}

resource "google_secret_manager_secret_version" "runtime_settings" {
  for_each    = local.runtime_settings
  secret      = google_secret_manager_secret.runtime_settings[each.key].id
  secret_data = jsonencode(each.value)

  # A deploy between destroy and create would find no version.
  lifecycle {
    create_before_destroy = true
  }
}

resource "google_secret_manager_secret_iam_member" "deployer_reads_settings" {
  for_each  = local.runtime_settings
  secret_id = google_secret_manager_secret.runtime_settings[each.key].id
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${google_service_account.deployer.email}"
}
