# Empty secrets. Andy adds each value from the clipboard (runbook step 7), so no value passes through
# Terraform or its state. Three are filled another way: see "Keys" in video-forecast.tf, and
# deploy-push-key.sh, which makes the key that signs phone notifications (ADR-0283).

locals {
  # Which accounts read each secret; nothing gets a project-wide accessor role.
  # The digest no longer uses the push key (ADR-0337). It keeps this read until a deploy has taken the key out
  # of its job: Cloud Run refuses a run whose secret it can't read.
  secret_readers = {
    "medi-anthropic-api-key"    = { api = google_service_account.api.email, digest = google_service_account.digest.email, video-forecast = google_service_account.video_forecast.email }
    "medi-caic-owner-email"     = { api = google_service_account.api.email, digest = google_service_account.digest.email }
    "medi-resend-api-key"       = { api = google_service_account.api.email, digest = google_service_account.digest.email, alert-check = google_service_account.alert_check.email }
    "medi-google-client-secret" = { web = google_service_account.web.email }
    "medi-push-private-key"     = { api = google_service_account.api.email, digest = google_service_account.digest.email, alert-check = google_service_account.alert_check.email }
    "medi-gemini-api-key"       = { video-forecast = google_service_account.video_forecast.email }
    "medi-youtube-api-key"      = { video-forecast = google_service_account.video_forecast.email }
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
