data "google_project" "this" {
  project_id = var.project_id
}

module "project_env" {
  source     = "../modules/project-env"
  project_id = var.project_id
  services = [
    "billingbudgets.googleapis.com",
    "cloudbilling.googleapis.com",
    "cloudresourcemanager.googleapis.com",
    "serviceusage.googleapis.com",
    "storage.googleapis.com",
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
