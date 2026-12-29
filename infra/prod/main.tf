data "google_project" "this" {
  project_id = var.project_id
}

module "project_env" {
  source     = "../modules/project-env"
  project_id = var.project_id
  services = [
    "artifactregistry.googleapis.com",
    "billingbudgets.googleapis.com",
    "cloudbilling.googleapis.com",
    "cloudresourcemanager.googleapis.com",
    "cloudscheduler.googleapis.com",
    "firebaserules.googleapis.com",
    "firestore.googleapis.com",
    "iam.googleapis.com",
    "iamcredentials.googleapis.com",  # deploys' short-lived tokens
    "identitytoolkit.googleapis.com", # Google sign-in and the digest's account lookup
    "run.googleapis.com",
    "secretmanager.googleapis.com",
    "serviceusage.googleapis.com",
    "storage.googleapis.com",
    "sts.googleapis.com", # deploys sign in from GitHub
  ]
}

module "budget" {
  source             = "../modules/project-budget"
  billing_account_id = var.billing_account_id
  project_number     = data.google_project.this.number
  display_name       = "medi-prod monthly"
  amount_usd         = 10
  thresholds         = [0.5, 0.9, 1.0]

  depends_on = [module.project_env]
}
