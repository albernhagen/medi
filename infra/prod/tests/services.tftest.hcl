# Plan-only tests of each runbook stage: a mock provider, no credentials, nothing is created.

mock_provider "google" {
  mock_resource "google_service_account" {
    defaults = {
      name = "projects/medi-prod-4821/serviceAccounts/mock@medi-prod-4821.iam.gserviceaccount.com"
    }
  }
  mock_data "google_project" {
    defaults = {
      number = "123456789012"
    }
  }
}

variables {
  project_id         = "medi-prod-4821"
  billing_account_id = "ABCDEF-012345-6789AB"
  alert_email        = "andy@example.com"
}

run "foundation" {
  command = plan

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
    condition = (
      google_firestore_field.mcp_grants_ttl.collection == "mcpGrants" &&
      google_firestore_field.mcp_grants_ttl.field == "expiresAt" &&
      length(google_firestore_field.mcp_grants_ttl.ttl_config) == 1
    )
    error_message = "Claude's codes and tokens must be deleted after their expiresAt."
  }
  assert {
    condition = (
      google_firestore_field.snowpack_summaries_ttl.collection == "snowpackSummaries" &&
      google_firestore_field.snowpack_summaries_ttl.field == "expiresAt" &&
      length(google_firestore_field.snowpack_summaries_ttl.ttl_config) == 1
    )
    error_message = "Saved snowpack summaries must be deleted after their expiresAt."
  }
  assert {
    condition     = strcontains(google_firebaserules_ruleset.firestore.source[0].files[0].content, "allow read, write: if false;")
    error_message = "The deployed rules must refuse every client."
  }
  assert {
    condition = toset(keys(google_secret_manager_secret_iam_member.reader)) == toset([
      "medi-anthropic-api-key/api", "medi-anthropic-api-key/digest", "medi-anthropic-api-key/video-forecast",
      "medi-caic-owner-email/api", "medi-caic-owner-email/digest",
      "medi-resend-api-key/api", "medi-resend-api-key/digest", "medi-google-client-secret/web",
      "medi-push-private-key/api",
      "medi-resend-api-key/alert-check", "medi-push-private-key/alert-check",
      "medi-gemini-api-key/video-forecast", "medi-youtube-api-key/video-forecast",
    ])
    error_message = "Each secret may be read only by the accounts that use it."
  }
  assert {
    condition = toset(keys(google_secret_manager_secret_iam_member.deployer_makes_push_key)) == toset([
      "roles/secretmanager.viewer", "roles/secretmanager.secretVersionAdder",
    ])
    error_message = "A deploy may add the notification key and see that it exists, never read it."
  }
  assert {
    condition     = length(google_cloud_run_domain_mapping.web) == 0 && length(google_cloud_scheduler_job.digest) == 0 && length(google_cloud_scheduler_job.alert_check) == 0
    error_message = "The domain and the schedules that send email come in later steps."
  }
}

run "the_api_only_reads_logs" {
  command = apply # an account's email is known only after an apply; the provider is a mock

  assert {
    condition = (
      google_project_iam_member.api_reads_logs.role == "roles/logging.viewer" &&
      google_project_iam_member.api_reads_logs.project == "medi-prod-4821" &&
      google_project_iam_member.api_reads_logs.member == "serviceAccount:${google_service_account.api.email}"
    )
    error_message = "The API's account may read the project's logs, and not change or delete them."
  }
  assert {
    condition     = google_project_iam_member.firestore["api"].role == "roles/datastore.user"
    error_message = "The API's only other project role must stay the database's."
  }
}

run "services_are_capped_and_only_web_is_public" {
  command = plan

  assert {
    condition     = alltrue([for s in [local.api_settings, local.web_settings] : s.maxInstances == 1 && s.minInstances == 0])
    error_message = "Both services must scale to zero and stop at one instance."
  }
  assert {
    condition     = google_cloud_run_v2_service.api.invoker_iam_disabled == false && google_cloud_run_v2_service.web.invoker_iam_disabled == true
    error_message = "Only the web service may be public."
  }
  assert {
    condition     = google_cloud_run_v2_service_iam_member.web_invokes_api.role == "roles/run.invoker"
    error_message = "The web service's account must be able to invoke the API."
  }
  assert {
    condition     = toset(keys(local.api_settings.secrets)) == toset(["MEDI_ANTHROPIC_APIKEY", "MEDI_CAIC_OWNEREMAIL", "MEDI_PUSH_PRIVATEKEY"])
    error_message = "The API's secrets must come from Secret Manager, not plain values."
  }
  assert {
    condition     = local.api_settings.env["MEDI_OWNEREMAIL"] == "andy@example.com" && !contains(local.api_settings.publicEnv, "MEDI_OWNEREMAIL")
    error_message = "The owner is alert_email unless owner_email says otherwise, and a deploy must not print it."
  }
  assert {
    condition     = local.api_settings.env["MEDI_CAIC_COLLECT"] == "true" && !contains(keys(local.digest_settings.env), "MEDI_CAIC_COLLECT")
    error_message = "Only the API collects CAIC's avalanches."
  }
  assert {
    condition     = !contains(keys(local.api_settings.env), "MEDI_DIGEST_FROM")
    error_message = "Without a sender the API must not send welcome emails."
  }
  assert {
    condition     = length(local.web_settings.secrets) == 0
    error_message = "The web service must not name a secret that has no value yet."
  }
}

run "the_video_job_is_bounded_and_reads_only_its_keys" {
  command = plan

  assert {
    condition     = local.video_forecast_settings.maxRetries == 0 && local.video_forecast_settings.timeout == "600s" && google_cloud_scheduler_job.video_forecast.time_zone == "America/Denver"
    error_message = "A video run must not retry or outlast 10 minutes, and must follow Denver time."
  }
  assert {
    condition     = toset(keys(local.video_forecast_settings.secrets)) == toset(["MEDI_ANTHROPIC_APIKEY", "MEDI_GEMINI_APIKEY", "MEDI_YOUTUBE_APIKEY"])
    error_message = "The job's keys must come from Secret Manager, and it needs no others."
  }
  assert {
    condition     = google_apikeys_key.youtube.restrictions[0].api_targets[*].service == tolist(["youtube.googleapis.com"])
    error_message = "The YouTube key must work for the YouTube Data API only."
  }
}

run "the_forecast_check_job_is_bounded_and_its_records_stay" {
  command = plan

  assert {
    condition     = local.forecast_check_settings.maxRetries == 0 && local.forecast_check_settings.timeout == "300s" && google_cloud_scheduler_job.forecast_check.time_zone == "America/Denver"
    error_message = "A run must not retry or outlast 5 minutes, and must follow Denver time."
  }
  assert {
    condition     = length(local.forecast_check_settings.secrets) == 0 && google_service_account.forecast_check.account_id == "medi-forecast-check"
    error_message = "The job needs Firestore only: no secrets, and an account of its own."
  }
  assert {
    condition     = google_cloud_run_v2_job_iam_member.scheduler_runs_forecast_check.role == "roles/run.invoker"
    error_message = "Only the scheduler's account may be allowed to start the job."
  }
  assert {
    condition     = google_firestore_field.forecast_records_models.collection == "forecastRecords" && length(google_firestore_field.forecast_records_models.ttl_config) == 0
    error_message = "Forecast records must never expire."
  }
  assert {
    condition     = google_monitoring_alert_policy.forecast_check.conditions[0].condition_threshold[0].threshold_value == 0
    error_message = "One failed run must send an email: the day can't be recorded later."
  }
}

run "the_benchmark_job_runs_once_a_day_with_firestore_only" {
  command = plan

  assert {
    condition = (
      google_cloud_run_v2_job.benchmark.name == "medi-benchmark" &&
      google_cloud_run_v2_job.benchmark.template[0].task_count == 1 &&
      google_cloud_run_v2_job.benchmark.template[0].parallelism == 1 &&
      google_cloud_run_v2_job.benchmark.template[0].template[0].max_retries == 1
    )
    error_message = "A run must be one task with one retry at most."
  }
  assert {
    condition     = local.benchmark_settings.command == "/app/benchmark" && local.benchmark_settings.maxRetries == 1 && local.benchmark_settings.timeout == "360s"
    error_message = "Each deploy must ship the benchmark command, one retry and a time limit."
  }
  assert {
    condition     = google_cloud_scheduler_job.benchmark.schedule == "20 8 * * *" && google_cloud_scheduler_job.benchmark.time_zone == "America/Denver" && length(google_cloud_scheduler_job.benchmark.retry_config) == 0
    error_message = "The job must start once a day, Denver time, with no scheduler retries."
  }
  assert {
    condition     = google_service_account.benchmark.account_id == "medi-benchmark" && google_project_iam_member.firestore["benchmark"].role == "roles/datastore.user" && length(local.benchmark_settings.secrets) == 0
    error_message = "The job needs an account of its own with Firestore only, and no secrets."
  }
  assert {
    condition     = google_cloud_run_v2_job_iam_member.scheduler_runs_benchmark.name == "medi-benchmark" && google_cloud_run_v2_job_iam_member.scheduler_runs_benchmark.role == "roles/run.invoker"
    error_message = "The scheduler's account must be able to start the job, and nothing more."
  }
  assert {
    condition = (
      google_cloud_run_v2_job_iam_member.deployer_benchmark.name == "medi-benchmark" &&
      google_cloud_run_v2_job_iam_member.deployer_benchmark.role == "roles/run.developer" &&
      google_service_account_iam_member.deployer_acts_as["benchmark"].role == "roles/iam.serviceAccountUser" &&
      contains(keys(google_secret_manager_secret.runtime_settings), "medi-benchmark")
    )
    error_message = "A deploy must be able to update the job, act as its account and find its settings."
  }
}

run "only_the_right_github_jobs_sign_in" {
  command = apply # the pool's name is known only after an apply; the provider is a mock

  assert {
    condition     = endswith(google_service_account_iam_member.deployer_wif.member, "/attribute.workflow_ref/albernhagen/medi/.github/workflows/deploy-prod.yml@refs/heads/main")
    error_message = "Only deploy-prod.yml on main may sign in as the deployer."
  }
  assert {
    condition     = strcontains(google_iam_workload_identity_pool_provider.github.attribute_condition, "assertion.repository_id == '1082664729'")
    error_message = "Only this repo may sign in, by its ID."
  }
  assert {
    condition     = endswith(google_service_account_iam_member.planner_wif.member, "/subject/repo:albernhagen/medi:environment:plan")
    error_message = "Only a job in the plan environment may sign in as the planner."
  }
  assert {
    condition     = endswith(google_service_account_iam_member.applier_wif.member, "/attribute.applies/yes") && google_iam_workload_identity_pool_provider.github.attribute_mapping["attribute.applies"] == "assertion.sub == 'repo:albernhagen/medi:environment:apply' && assertion.workflow_ref == 'albernhagen/medi/.github/workflows/terraform-apply.yml@refs/heads/main' ? 'yes' : 'no'"
    error_message = "Only terraform-apply.yml on main, in the environment that waits for approval, may apply."
  }
  assert {
    condition     = endswith(google_service_account_iam_member.checker_wif.member, "/attribute.workflow_ref/albernhagen/medi/.github/workflows/terraform-apply.yml@refs/heads/main")
    error_message = "Only terraform-apply.yml on main may read everything."
  }
  assert {
    condition     = google_storage_bucket_iam_member.planner_reads_state.role == "roles/storage.objectViewer" && toset(keys(google_project_iam_member.planner)) == toset(["roles/browser", "roles/serviceusage.serviceUsageConsumer"])
    error_message = "The planner may only read the state and the project's name and number."
  }
  assert {
    condition     = endswith(google_service_account_iam_member.restorer_wif.member, "/attribute.restores/yes") && google_iam_workload_identity_pool_provider.github.attribute_mapping["attribute.restores"] == "assertion.sub == 'repo:albernhagen/medi:environment:apply' && assertion.workflow_ref == 'albernhagen/medi/.github/workflows/restore-practice.yml@refs/heads/main' ? 'yes' : 'no'"
    error_message = "Only restore-practice.yml on main, in the environment that waits for approval, may practice a restore."
  }
  assert {
    condition = (
      google_service_account.restorer.account_id == "medi-restore" &&
      google_project_iam_member.restorer_restores.role == "roles/datastore.restoreAdmin" &&
      google_project_iam_member.restorer_owns_copy.condition[0].expression == "resource.name == \"projects/medi-prod-4821/databases/restore-practice\""
    )
    error_message = "The practice restore may only read and delete its own copy, never the live database."
  }
}

# Editing a comment mustn't ask for an apply, and every rule must still be sent.
run "firestore_rules_are_sent_without_comments" {
  command = plan

  assert {
    condition = google_firebaserules_ruleset.firestore.source[0].files[0].content == join("", [
      for line in split("\n", trimspace(file("../../firestore.rules"))) : "${line}\n" if !startswith(trimspace(line), "//")
    ])
    error_message = "Only the lines that are just a comment may be left out."
  }
  assert {
    condition     = strcontains(google_firebaserules_ruleset.firestore.source[0].files[0].content, "allow read, write: if false;")
    error_message = "The rule that refuses every client must be sent."
  }
}

# A new setting must never bring the image back under Terraform (ADR-0110).
run "a_setting_change_leaves_the_running_revision_alone" {
  command = plan

  variables {
    custom_domain = "medi-next.andybernhagen.com"
  }

  assert {
    condition     = strcontains(nonsensitive(google_secret_manager_secret_version.runtime_settings["medi-api"].secret_data), "medi-next")
    error_message = "The next deploy must get the new setting."
  }
  assert {
    condition     = google_cloud_run_v2_service.api.template[0].containers[0].image == "us-docker.pkg.dev/cloudrun/container/hello"
    error_message = "Terraform must not touch the API's template."
  }
}

# Steps 9 to 12.
run "everything_on" {
  command = plan

  variables {
    map_custom_domain       = true
    google_client_id        = "1234-abc.apps.googleusercontent.com"
    firebase_api_key        = "test-key"
    digest_from             = "Medi <digest@example.com>"
    digest_schedule_enabled = true
    owner_email             = "owner@example.com"
  }

  assert {
    condition = (
      local.api_settings.secrets["MEDI_RESEND_APIKEY"] == "medi-resend-api-key:latest" &&
      local.api_settings.env["MEDI_DIGEST_FROM"] == "Medi <digest@example.com>" &&
      local.api_settings.env["MEDI_OWNEREMAIL"] == "owner@example.com"
    )
    error_message = "The API needs the owner, and the key and sender for welcome emails."
  }

  assert {
    condition     = google_cloud_run_domain_mapping.web[0].name == "medi.andybernhagen.com"
    error_message = "The site must be served at medi.andybernhagen.com."
  }
  assert {
    condition     = local.web_settings.secrets["MEDI_GOOGLE_CLIENTSECRET"] == "medi-google-client-secret:latest"
    error_message = "Sign-in needs the OAuth client secret."
  }
  assert {
    condition     = local.digest_settings.maxRetries == 0 && local.digest_settings.timeout == "600s"
    error_message = "A digest run must not retry or outlast the 15 minutes to the next one."
  }
  assert {
    condition     = toset(keys(local.digest_settings.secrets)) == toset(["MEDI_ANTHROPIC_APIKEY", "MEDI_CAIC_OWNEREMAIL", "MEDI_RESEND_APIKEY"])
    error_message = "The job's secrets must come from Secret Manager, not plain values."
  }
  assert {
    condition     = length(google_monitoring_alert_policy.site_down) == 1 && length(google_monitoring_alert_policy.digest) == 1 && length(google_cloud_scheduler_job.digest) == 3 && alltrue([for j in google_cloud_scheduler_job.digest : j.time_zone == "America/Denver"])
    error_message = "The digest must start from 05:30 to 07:30 Denver time, with the site and the digest alerting."
  }
}

run "the_alert_job_runs_all_day_with_only_its_two_keys" {
  command = plan

  variables {
    digest_from             = "Medi <digest@example.com>"
    digest_schedule_enabled = true
  }

  assert {
    condition     = google_cloud_scheduler_job.alert_check[0].schedule == "10,40 * * * *" && google_cloud_scheduler_job.alert_check[0].time_zone == "America/Denver" && length(google_cloud_scheduler_job.alert_check[0].retry_config) == 0
    error_message = "The job must start every 30 minutes, day and night, with no scheduler retries."
  }
  assert {
    condition = (
      google_cloud_run_v2_job.alert_check.name == "medi-alerts" &&
      google_cloud_run_v2_job.alert_check.template[0].task_count == 1 &&
      google_cloud_run_v2_job.alert_check.template[0].parallelism == 1 &&
      local.alert_check_settings.maxRetries == 0 &&
      tonumber(trimsuffix(local.alert_check_settings.timeout, "s")) < 300
    )
    error_message = "A run must be one task under 5 minutes, with no retry."
  }
  assert {
    condition     = local.alert_check_settings.command == "/app/alerts" && toset(keys(local.alert_check_settings.env)) == toset(["MEDI_APP_USERAGENT", "MEDI_AUTH_PROJECTID", "MEDI_DIGEST_FROM", "MEDI_PUBLIC_URL"])
    error_message = "Each deploy must ship the alert command and every setting it refuses to start without."
  }
  assert {
    condition = (
      toset(keys(local.alert_check_settings.secrets)) == toset(["MEDI_PUSH_PRIVATEKEY", "MEDI_RESEND_APIKEY"]) &&
      local.alert_check_settings.secrets["MEDI_PUSH_PRIVATEKEY"] == "medi-push-private-key:latest" &&
      local.alert_check_settings.secrets["MEDI_RESEND_APIKEY"] == "medi-resend-api-key:latest"
    )
    error_message = "The job gets the Resend key and the notification key, and no other secret."
  }
  assert {
    condition = (
      google_service_account.alert_check.account_id == "medi-alerts" &&
      google_project_iam_member.firestore["alert-check"].role == "roles/datastore.user" &&
      google_project_iam_member.alert_check_reads_accounts.role == "roles/firebaseauth.viewer"
    )
    error_message = "The job needs an account of its own that uses Firestore and only reads sign-in accounts."
  }
  assert {
    condition     = google_cloud_run_v2_job_iam_member.scheduler_runs_alert_check.name == "medi-alerts" && google_cloud_run_v2_job_iam_member.scheduler_runs_alert_check.role == "roles/run.invoker"
    error_message = "The scheduler's account must be able to start the job, and nothing more."
  }
  assert {
    condition = (
      google_cloud_run_v2_job_iam_member.deployer_alert_check.name == "medi-alerts" &&
      google_cloud_run_v2_job_iam_member.deployer_alert_check.role == "roles/run.developer" &&
      google_service_account_iam_member.deployer_acts_as["alert-check"].role == "roles/iam.serviceAccountUser" &&
      contains(keys(google_secret_manager_secret.runtime_settings), "medi-alerts")
    )
    error_message = "A deploy must be able to update the job, act as its account and find its settings."
  }
  assert {
    condition     = google_monitoring_alert_policy.alert_check[0].conditions[0].condition_threshold[0].threshold_value == 2 && google_monitoring_alert_policy.alert_check[0].conditions[0].condition_threshold[0].aggregations[0].alignment_period == "4800s"
    error_message = "3 failures in 80 minutes, which hold at most 3 runs, must send an email, and fewer must not."
  }
  assert {
    condition = (
      google_monitoring_alert_policy.alert_check[0].combiner == "OR" &&
      google_monitoring_alert_policy.alert_check[0].conditions[1].condition_absent[0].duration == "7200s" &&
      google_monitoring_alert_policy.alert_check[0].conditions[1].condition_absent[0].filter == "resource.type = \"cloud_run_job\" AND resource.labels.job_name = \"medi-alerts\" AND metric.type = \"run.googleapis.com/job/completed_execution_count\" AND metric.labels.result = \"succeeded\""
    )
    error_message = "2 hours with no successful run of the alert job must send an email on its own."
  }
  assert {
    condition     = strcontains(google_monitoring_alert_policy.alert_check[0].documentation[0].content, "The spending stop also causes this email")
    error_message = "The email must say that the spending stop causes it too."
  }
  assert {
    condition     = local.digest_settings.env["MEDI_DIGEST_ALERTS"] == "off"
    error_message = "The digest must stop running the alert check once the job exists."
  }
}

run "refuses_a_schedule_without_a_sender" {
  command = plan

  variables {
    digest_schedule_enabled = true
  }

  expect_failures = [var.digest_schedule_enabled]
}

run "refuses_another_projects_name" {
  command = plan

  variables {
    custom_domain = "mail.andybernhagen.com"
  }

  expect_failures = [var.custom_domain]
}

# The rehearsal runs on the live site every few hours, so it must never change anything (ADR-0129).
run "the_spending_stop_rehearses_without_changing_anything" {
  command = plan

  assert {
    condition = one([
      for s in yamldecode(google_workflows_workflow.spending_stop.source_contents).main.steps : s.rehearse.args.validateOnly && s.rehearse.args.body.scaling.scalingMode == "AUTOMATIC"
      if can(s.rehearse)
    ])
    error_message = "The rehearsal must only validate, and must name the normal scaling."
  }
  assert {
    condition     = length(google_monitoring_alert_policy.spending_stop.conditions) == 2
    error_message = "Both a failed run and no run at all must send an email."
  }
}

run "refuses_a_spending_stop_inside_the_budget" {
  command = plan

  variables {
    spending_stop_usd = 5
  }

  expect_failures = [var.spending_stop_usd]
}
