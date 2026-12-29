# Plan-only tests of each runbook stage: a mock provider, no credentials, nothing is created.

mock_provider "google" {
  mock_data "google_project" {
    defaults = {
      number = "123456789012"
    }
  }
}

variables {
  project_id         = "medi-prod-4821"
  billing_account_id = "ABCDEF-012345-6789AB"
}

# Step 6.
run "foundation_runs_nothing" {
  command = plan

  assert {
    condition     = length(google_cloud_run_v2_service.api) + length(google_cloud_run_v2_service.web) + length(google_cloud_run_v2_job.digest) == 0
    error_message = "Nothing may run before image_tag is set."
  }
  assert {
    condition     = google_firestore_database.default.delete_protection_state == "DELETE_PROTECTION_ENABLED"
    error_message = "The database must be protected from deletion."
  }
  assert {
    condition = (
      google_firestore_field.open_meteo_answers_ttl.collection == "openMeteoAnswers" &&
      google_firestore_field.open_meteo_answers_ttl.field == "expiresAt" &&
      length(google_firestore_field.open_meteo_answers_ttl.ttl_config) == 1
    )
    error_message = "Saved forecasts must be deleted after their expiresAt."
  }
  assert {
    condition     = strcontains(google_firebaserules_ruleset.firestore.source[0].files[0].content, "allow read, write: if false;")
    error_message = "The deployed rules must refuse every client."
  }
  assert {
    condition = toset(keys(google_secret_manager_secret_iam_member.reader)) == toset([
      "medi-anthropic-api-key/api", "medi-anthropic-api-key/digest",
      "medi-caic-owner-email/api", "medi-caic-owner-email/digest",
      "medi-resend-api-key/digest", "medi-google-client-secret/web",
    ])
    error_message = "Each secret may be read only by the accounts that use it."
  }
}

# Step 8.
run "services_are_capped_and_only_web_is_public" {
  command = plan

  variables {
    image_tag = "0123abc"
  }

  assert {
    condition = alltrue([
      for s in [google_cloud_run_v2_service.api[0], google_cloud_run_v2_service.web[0]] :
      s.template[0].scaling[0].max_instance_count == 1 && s.template[0].scaling[0].min_instance_count == 0
    ])
    error_message = "Both services must scale to zero and stop at one instance."
  }
  assert {
    condition     = google_cloud_run_v2_service.api[0].invoker_iam_disabled == false && google_cloud_run_v2_service.web[0].invoker_iam_disabled == true
    error_message = "Only the web service may be public."
  }
  assert {
    condition     = google_cloud_run_v2_service_iam_member.web_invokes_api[0].role == "roles/run.invoker"
    error_message = "The web service's account must be able to invoke the API."
  }
  assert {
    condition = alltrue([
      for e in google_cloud_run_v2_service.api[0].template[0].containers[0].env :
      length(e.value_source) == 1 if contains(["MEDI_ANTHROPIC_APIKEY", "MEDI_CAIC_OWNEREMAIL"], e.name)
    ])
    error_message = "The API's secrets must come from Secret Manager, not plain values."
  }
  assert {
    condition     = !contains([for e in google_cloud_run_v2_service.web[0].template[0].containers[0].env : e.name], "MEDI_GOOGLE_CLIENTSECRET")
    error_message = "The web service must not name a secret that has no value yet."
  }
  assert {
    condition     = length(google_cloud_run_domain_mapping.web) == 0 && length(google_cloud_run_v2_job.digest) == 0
    error_message = "The domain and the digest come in later steps."
  }
}

# Steps 9 to 12.
run "everything_on" {
  command = plan

  variables {
    image_tag               = "0123abc"
    map_custom_domain       = true
    google_client_id        = "1234-abc.apps.googleusercontent.com"
    firebase_api_key        = "test-key"
    digest_from             = "Medi <digest@example.com>"
    digest_schedule_enabled = true
  }

  assert {
    condition     = google_cloud_run_domain_mapping.web[0].name == "medi.andybernhagen.com"
    error_message = "The site must be served at medi.andybernhagen.com."
  }
  assert {
    condition     = contains([for e in google_cloud_run_v2_service.web[0].template[0].containers[0].env : e.name], "MEDI_GOOGLE_CLIENTSECRET")
    error_message = "Sign-in needs the OAuth client secret."
  }
  assert {
    condition     = google_cloud_run_v2_job.digest[0].template[0].template[0].max_retries == 0 && google_cloud_run_v2_job.digest[0].template[0].template[0].timeout == "600s"
    error_message = "A digest run must not retry or outlast the 15 minutes to the next one."
  }
  assert {
    condition = alltrue([
      for e in google_cloud_run_v2_job.digest[0].template[0].template[0].containers[0].env :
      length(e.value_source) == 1 if contains(["MEDI_ANTHROPIC_APIKEY", "MEDI_CAIC_OWNEREMAIL", "MEDI_RESEND_APIKEY"], e.name)
    ])
    error_message = "The job's secrets must come from Secret Manager, not plain values."
  }
  assert {
    condition     = length(google_cloud_scheduler_job.digest) == 3 && alltrue([for j in google_cloud_scheduler_job.digest : j.time_zone == "America/Denver"])
    error_message = "The digest must start from 05:30 to 07:30 Denver time."
  }
}

run "digest_waits_for_the_schedule_switch" {
  command = plan

  variables {
    image_tag   = "0123abc"
    digest_from = "Medi <digest@example.com>"
  }

  assert {
    condition     = length(google_cloud_run_v2_job.digest) == 1 && length(google_cloud_scheduler_job.digest) == 0
    error_message = "The job must be runnable by hand before it runs on a schedule."
  }
}

run "refuses_a_moving_image_tag" {
  command = plan

  variables {
    image_tag = "latest"
  }

  expect_failures = [var.image_tag]
}

run "refuses_another_projects_name" {
  command = plan

  variables {
    custom_domain = "mail.andybernhagen.com"
  }

  expect_failures = [var.custom_domain]
}
