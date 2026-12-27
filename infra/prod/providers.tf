provider "google" {
  project = var.project_id
  region  = var.region

  # The budget API needs a quota project; bill its calls to this one.
  user_project_override = true
  billing_project       = var.project_id
}
