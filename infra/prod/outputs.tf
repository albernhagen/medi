output "project_number" {
  description = "The prod project's number."
  value       = data.google_project.this.number
}

output "budget_name" {
  description = "The budget's resource name."
  value       = module.budget.name
}
