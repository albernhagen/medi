# Empty secrets only. Andy adds each value from the clipboard (runbook step 7), so no value passes
# through Terraform or its state.

locals {
  # Which accounts read each secret; nothing gets a project-wide accessor role.
  secret_readers = {
    "medi-anthropic-api-key"    = { api = google_service_account.api.email, digest = google_service_account.digest.email }
    "medi-caic-owner-email"     = { api = google_service_account.api.email, digest = google_service_account.digest.email }
    "medi-resend-api-key"       = { api = google_service_account.api.email, digest = google_service_account.digest.email }
    "medi-google-client-secret" = { web = google_service_account.web.email }
  }
  secret_grants = merge([
    for secret, readers in local.secret_readers : {
      for who, email in readers : "${secret}/${who}" => { secret = secret, email = email }
    }
  ]...)
}

resource "google_secret_manager_secret" "this" {
  for_each  = local.secret_readers
  secret_id = each.key

  replication {
    auto {}
  }

  depends_on = [module.project_env]
}

resource "google_secret_manager_secret_iam_member" "reader" {
  for_each  = local.secret_grants
  secret_id = google_secret_manager_secret.this[each.value.secret].id
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${each.value.email}"
}
