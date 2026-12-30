data "google_project" "this" {
  project_id = var.project_id
}

module "project_env" {
  source     = "../modules/project-env"
  project_id = var.project_id
  services = [
    "apikeys.googleapis.com", # makes the YouTube key
    "artifactregistry.googleapis.com",
    "billingbudgets.googleapis.com",
    "cloudbilling.googleapis.com",
    "cloudresourcemanager.googleapis.com",
    "cloudscheduler.googleapis.com",
    "eventarc.googleapis.com", # the spending stop, with pubsub and workflows
    "firebaserules.googleapis.com",
    "firestore.googleapis.com",
    "iam.googleapis.com",
    "iamcredentials.googleapis.com",  # deploys' short-lived tokens
    "identitytoolkit.googleapis.com", # Google sign-in and the digest's account lookup
    "monitoring.googleapis.com",
    "pubsub.googleapis.com",
    "run.googleapis.com",
    "secretmanager.googleapis.com",
    "serviceusage.googleapis.com",
    "storage.googleapis.com",
    "sts.googleapis.com", # deploys sign in from GitHub
    "workflows.googleapis.com",
    "youtube.googleapis.com", # finds the newest forecast video
  ]
}

module "budget" {
  source             = "../modules/project-budget"
  billing_account_id = var.billing_account_id
  project_number     = data.google_project.this.number
  display_name       = "medi-prod monthly"
  amount_usd         = 10
  thresholds         = [0.5, 0.9, 1.0, var.spending_stop_usd / 10]
  pubsub_topic       = google_pubsub_topic.budget.id

  depends_on = [module.project_env]
}
