# Who plans (ADR-0112): terraform-plan.yml, on PRs that change this folder, as medi-tf-plan. It reads
# the state and nothing else: the plan runs with -refresh=false, so it never asks Google what is live.

resource "google_service_account" "planner" {
  account_id   = "medi-tf-plan"
  display_name = "Terraform plan on PRs (read-only)"
  depends_on   = [module.project_env]
}

# Only a job in the repo's `plan` environment. Andy Intelligence's secrets check opens that to main
# and to PRs that change no workflow; connect-plan.sh sets it up.
resource "google_service_account_iam_member" "planner_wif" {
  service_account_id = google_service_account.planner.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "principal://iam.googleapis.com/${google_iam_workload_identity_pool.github.name}/subject/repo:${var.github_repository}:environment:plan"
}

# The plan takes no lock, so reading is enough.
resource "google_storage_bucket_iam_member" "planner_reads_state" {
  bucket = "${var.project_id}-tfstate"
  role   = "roles/storage.objectViewer"
  member = "serviceAccount:${google_service_account.planner.email}"
}

# For the project's number, and to bill the API call to this project (providers.tf).
resource "google_project_iam_member" "planner" {
  for_each = toset(["roles/browser", "roles/serviceusage.serviceUsageConsumer"])
  project  = var.project_id
  role     = each.value
  member   = "serviceAccount:${google_service_account.planner.email}"
}
