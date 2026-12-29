# Images deploy-prod.yml pushes on each merge. Old ones are deleted, so storage stays at a few GB
# at most ($0.10 per GB a month past 0.5 GB).

resource "google_artifact_registry_repository" "images" {
  location               = var.region
  repository_id          = "medi"
  format                 = "DOCKER"
  description            = "Medi's api and web images"
  cleanup_policy_dry_run = false

  # The newest 10 of each image stay whatever their age: Cloud Run needs the image to start.
  cleanup_policies {
    id     = "keep-recent"
    action = "KEEP"
    most_recent_versions {
      keep_count = 10
    }
  }
  cleanup_policies {
    id     = "delete-old"
    action = "DELETE"
    condition {
      older_than = "604800s" # 7 days
    }
  }

  depends_on = [module.project_env]
}

locals {
  image_base = "${var.region}-docker.pkg.dev/${var.project_id}/${google_artifact_registry_repository.images.repository_id}"
}
