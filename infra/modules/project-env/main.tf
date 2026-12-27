terraform {
  required_version = ">= 1.16, < 2.0"
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 8.8"
    }
  }
}

variable "project_id" {
  description = "Project to turn the APIs on in."
  type        = string
}

variable "services" {
  description = "APIs to turn on, for example storage.googleapis.com."
  type        = set(string)
}

resource "google_project_service" "this" {
  for_each = var.services

  project = var.project_id
  service = each.value

  # Turning an API off can break whatever still uses it; teardown deletes the project instead.
  disable_on_destroy = false
}

output "services" {
  description = "APIs this module manages."
  value       = sort([for s in google_project_service.this : s.service])
}
