# Runtime identities (docs/security/prod-infra.md). No keys are made: Cloud Run gives each service
# its account's tokens.
#
# | Account        | Runs             | Can                                                          |
# | -------------- | ---------------- | ------------------------------------------------------------ |
# | medi-web       | the web service  | invoke the API; read the Google client secret                |
# | medi-api       | the API          | read and write Firestore; read the Claude key, owner email and the project's logs |
# | medi-digest    | the digest job   | the same as the API but the logs, plus read sign-in accounts and the Resend key |
# | medi-forecast-check | the forecast check job | read and write Firestore                          |
# | medi-benchmark | the benchmark job | read and write Firestore                                    |
# | medi-alerts    | the alert check job | read and write Firestore; read sign-in accounts, the Resend key and the phone notification key |
# | medi-scheduler | Cloud Scheduler  | start the five jobs                                          |
#
# medi-video-forecast, which runs the video job, is in video-forecast.tf. medi-deploy, which GitHub Actions uses, is in deployer.tf, medi-tf-plan in planner.tf, and medi-tf-check and medi-tf-apply in applier.tf.

resource "google_service_account" "web" {
  account_id   = "medi-web"
  display_name = "Runtime: web"
  depends_on   = [module.project_env]
}

resource "google_service_account" "api" {
  account_id   = "medi-api"
  display_name = "Runtime: api"
  depends_on   = [module.project_env]
}

resource "google_service_account" "digest" {
  account_id   = "medi-digest"
  display_name = "Runtime: digest job"
  depends_on   = [module.project_env]
}

resource "google_service_account" "forecast_check" {
  account_id   = "medi-forecast-check"
  display_name = "Runtime: forecast check job"
  depends_on   = [module.project_env]
}

resource "google_service_account" "benchmark" {
  account_id   = "medi-benchmark"
  display_name = "Runtime: benchmark job"
  depends_on   = [module.project_env]
}

resource "google_service_account" "alert_check" {
  account_id   = "medi-alerts"
  display_name = "Runtime: alert check job"
  depends_on   = [module.project_env]
}

resource "google_service_account" "scheduler" {
  account_id   = "medi-scheduler"
  display_name = "Starts the digest job"
  depends_on   = [module.project_env]
}

# Firestore has no narrower grant than the project for a single database's documents.
resource "google_project_iam_member" "firestore" {
  for_each = {
    api            = google_service_account.api.email
    digest         = google_service_account.digest.email
    video-forecast = google_service_account.video_forecast.email
    forecast-check = google_service_account.forecast_check.email
    benchmark      = google_service_account.benchmark.email
    alert-check    = google_service_account.alert_check.email
  }
  project = var.project_id
  role    = "roles/datastore.user"
  member  = "serviceAccount:${each.value}"
}

# Medi's owner reads the services' and jobs' logs from Claude, through the API (ADR-0386). Read only. It covers
# every log in the project: a grant on one service's logs would need a log bucket of its own.
resource "google_project_iam_member" "api_reads_logs" {
  project = var.project_id
  role    = "roles/logging.viewer"
  member  = "serviceAccount:${google_service_account.api.email}"
}

# The digest finds each invited email's user ID in Firebase Auth. Read only.
resource "google_project_iam_member" "digest_reads_accounts" {
  project = var.project_id
  role    = "roles/firebaseauth.viewer"
  member  = "serviceAccount:${google_service_account.digest.email}"
}

# The alert check does too. Read only.
resource "google_project_iam_member" "alert_check_reads_accounts" {
  project = var.project_id
  role    = "roles/firebaseauth.viewer"
  member  = "serviceAccount:${google_service_account.alert_check.email}"
}
