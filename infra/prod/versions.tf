terraform {
  required_version = ">= 1.16, < 2.0"

  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 8.8"
    }
  }

  # Bucket and prefix come from `terraform init -backend-config=...` (runbook step 4),
  # so the project ID stays out of the repo.
  backend "gcs" {}
}
