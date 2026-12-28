# Images Andy builds and pushes by hand (runbook step 8). Old ones are deleted, so storage stays
# near the 0.5 GB free tier.

resource "google_artifact_registry_repository" "images" {
  location               = var.region
  repository_id          = "medi"
  format                 = "DOCKER"
  description            = "Medi's api and web images"
  cleanup_policy_dry_run = false

  # The newest 5 of each image stay whatever their age: Cloud Run needs the image to start.
  cleanup_policies {
    id     = "keep-recent"
    action = "KEEP"
    most_recent_versions {
      keep_count = 5
    }
  }
  cleanup_policies {
    id     = "delete-old"
    action = "DELETE"
    condition {
      older_than = "2592000s" # 30 days
    }
  }

  depends_on = [module.project_env]
}

locals {
  image_base = "${var.region}-docker.pkg.dev/${var.project_id}/${google_artifact_registry_repository.images.repository_id}"
}
