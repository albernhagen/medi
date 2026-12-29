output "project_number" {
  description = "The prod project's number."
  value       = data.google_project.this.number
}

output "budget_name" {
  description = "The budget's resource name."
  value       = module.budget.name
}

output "image_base" {
  description = "Where deploys push images: <image_base>/api and <image_base>/web."
  value       = local.image_base
}

output "web_url" {
  description = "The web service's own URL."
  value       = google_cloud_run_v2_service.web.uri
}

output "api_url" {
  description = "The private API's URL."
  value       = google_cloud_run_v2_service.api.uri
}

output "github_variables" {
  description = "The repo variables deploy-prod.yml, terraform-plan.yml and terraform-apply.yml read; infra/prod/connect-deploys.sh sets them."
  value = {
    GCP_PROJECT_ID   = var.project_id
    GCP_REGION       = var.region
    GCP_WIF_PROVIDER = google_iam_workload_identity_pool_provider.github.name
    GCP_DEPLOYER_SA  = google_service_account.deployer.email
    GCP_TF_PLAN_SA   = google_service_account.planner.email
    GCP_TF_CHECK_SA  = google_service_account.checker.email
    GCP_TF_APPLY_SA  = google_service_account.applier.email
    GCP_IMAGE_BASE   = local.image_base
  }
}
