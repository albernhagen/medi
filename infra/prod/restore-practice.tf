# Who practices a restore (ADR-0373): restore-practice.yml on main, as medi-restore, after Andy's
# approval. Google holds it to one database, the copy that practice-restore.sh makes and deletes. It
# can't read, change or delete the live one.

locals {
  restore_workflow = "${var.github_repository}/.github/workflows/restore-practice.yml@refs/heads/main"
}

resource "google_service_account" "restorer" {
  account_id   = "medi-restore" # restore-practice.yml spells it out
  display_name = "Practices a database restore, after Andy approves"
  depends_on   = [module.project_env]
}

# `restores` is "yes" only for that workflow on main, in the environment that waits for Andy (deployer.tf).
resource "google_service_account_iam_member" "restorer_wif" {
  service_account_id = google_service_account.restorer.name
  role               = "roles/iam.workloadIdentityUser"
  member             = "${local.github_pool}/attribute.restores/yes"
}

# Lists backups and restores one into a new database. A restore can't replace a database that exists, and
# this role can't read documents or delete anything.
resource "google_project_iam_member" "restorer_restores" {
  project = var.project_id
  role    = "roles/datastore.restoreAdmin"
  member  = "serviceAccount:${google_service_account.restorer.email}"
}

# Counts the copy's documents and deletes it. The condition leaves every other database out.
resource "google_project_iam_member" "restorer_owns_copy" {
  project = var.project_id
  role    = "roles/datastore.owner"
  member  = "serviceAccount:${google_service_account.restorer.email}"

  condition {
    title       = "only-the-practice-copy"
    description = "The database that practice-restore.sh makes and deletes."
    expression  = "resource.name == \"projects/${var.project_id}/databases/restore-practice\""
  }
}
