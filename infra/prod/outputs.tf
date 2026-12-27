output "project_number" {
  description = "The prod project's number."
  value       = data.google_project.this.number
}

output "budget_name" {
  description = "The budget's resource name."
  value       = module.budget.name
}

output "image_base" {
  description = "Where to push images: <image_base>/api:<tag> and <image_base>/web:<tag>."
  value       = local.image_base
}

output "web_url" {
  description = "The web service's own URL; null until image_tag is set."
  value       = one(google_cloud_run_v2_service.web[*].uri)
}

output "api_url" {
  description = "The private API's URL; null until image_tag is set."
  value       = one(google_cloud_run_v2_service.api[*].uri)
}
