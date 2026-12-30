# Who applies (ADR-0124): terraform-apply.yml on main, in two steps.
# medi-tf-check compares the settings with what is live, and can only read.
# medi-tf-apply makes the change. Only a job in the repo's `apply` environment can become it, and that
# waits for Andy's approval. connect-apply.sh sets the environment up.

locals {
  state_bucket   = "${var.project_id}-tfstate"
  apply_workflow = "${var.github_repository}/.github/workflows/terraform-apply.yml@refs/heads/main"
  github_pool    = "principalSet://iam.googleapis.com/${google_iam_workload_identity_pool.github.name}"
}

resource "google_service_account" "checker" {
  account_id   = "medi-tf-check"
  display_name = "Terraform plan on main (read-only)"
  depends_on   = [module.project_env]
}

resource "google_service_account_iam_member" "checker_wif" {
  service_account_id = google_service_account.checker.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "${local.github_pool}/attribute.workflow_ref/${local.apply_workflow}"
}

# Viewer can also read the database, so only code merged to main gets this account.
resource "google_project_iam_member" "checker" {
  for_each = toset([
    "roles/viewer",
    "roles/iam.securityReviewer",
    "roles/secretmanager.viewer",
    "roles/firebaserules.viewer",
    "roles/serviceusage.serviceUsageConsumer",
    "roles/serviceusage.apiKeysViewer", # compares the YouTube key
  ])
  project = var.project_id
  role    = each.value
  member  = "serviceAccount:${google_service_account.checker.email}"
}

# Terraform wrote this value too (video-forecast.tf), so it compares it.
resource "google_secret_manager_secret_iam_member" "checker_reads_youtube_key" {
  secret_id = google_secret_manager_secret.this["medi-youtube-api-key"].id
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${google_service_account.checker.email}"
}

resource "google_storage_bucket_iam_member" "checker_reads_state" {
  bucket = local.state_bucket
  role   = "roles/storage.objectViewer"
  member = "serviceAccount:${google_service_account.checker.email}"
}

# Terraform compares the settings it wrote. These hold no app secret.
resource "google_secret_manager_secret_iam_member" "checker_reads_settings" {
  for_each  = local.runtime_settings
  secret_id = google_secret_manager_secret.runtime_settings[each.key].id
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${google_service_account.checker.email}"
}

resource "google_service_account" "applier" {
  account_id   = "medi-tf-apply"
  display_name = "Terraform apply, after Andy approves"
  depends_on   = [module.project_env]
}

# `applies` is "yes" only for that workflow on main, in that environment (deployer.tf).
resource "google_service_account_iam_member" "applier_wif" {
  service_account_id = google_service_account.applier.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "${local.github_pool}/attribute.applies/yes"
}

# Terraform manages the project's IAM here, and whoever can do that can become owner anyway.
resource "google_project_iam_member" "applier" {
  project = var.project_id
  role    = "roles/owner"
  member  = "serviceAccount:${google_service_account.applier.email}"
}

resource "google_storage_bucket_iam_member" "applier_writes_state" {
  bucket = local.state_bucket
  role   = "roles/storage.objectAdmin"
  member = "serviceAccount:${google_service_account.applier.email}"
}

# The budget sits on the billing account, not in the project. Only a billing administrator can grant
# roles there, which no account here should be, so connect-apply.sh grants them instead of Terraform.
