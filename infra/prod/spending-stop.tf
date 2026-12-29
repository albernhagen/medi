# Takes the site offline when a month's bill reaches spending_stop_usd (ADR-0111). The same design as
# andy-intelligence's kill switch: budget -> Pub/Sub -> Eventarc -> a workflow. It never unlinks
# billing, which can delete data. How to turn the site back on: docs/runbooks/alerts.md.
# Google reports costs hours late, so the bill can end somewhat above the limit.

resource "google_pubsub_topic" "budget" {
  name                       = "budget-status"
  message_retention_duration = "86400s"
  depends_on                 = [module.project_env]
}

# Cloud Billing publishes as this Google-managed account.
resource "google_pubsub_topic_iam_member" "billing_publishes" {
  topic  = google_pubsub_topic.budget.id
  role   = "roles/pubsub.publisher"
  member = "serviceAccount:billing-budget-alert@system.gserviceaccount.com"
}

resource "google_service_account" "spending_stop" {
  account_id   = "medi-spending-stop"
  display_name = "Takes the site offline at the spending limit"
  depends_on   = [module.project_env]
}

resource "google_project_iam_custom_role" "spending_stop_service" {
  role_id     = "mediSpendingStopService"
  title       = "Spending stop: the web service"
  description = "Scale one Cloud Run service to zero. Granted on medi-web only."
  permissions = ["run.services.get", "run.services.update"]
  depends_on  = [module.project_env]
}

resource "google_cloud_run_v2_service_iam_member" "spending_stop" {
  name     = google_cloud_run_v2_service.web.name
  location = google_cloud_run_v2_service.web.location
  role     = google_project_iam_custom_role.spending_stop_service.name
  member   = "serviceAccount:${google_service_account.spending_stop.email}"
}

# Cloud Run asks for this when a service that runs as medi-web is updated.
resource "google_service_account_iam_member" "spending_stop_acts_as_web" {
  service_account_id = google_service_account.web.name
  role               = "roles/iam.serviceAccountUser"
  member             = "serviceAccount:${google_service_account.spending_stop.email}"
}

# On the project, because neither schedules nor Cloud Run operations have a narrower grant.
resource "google_project_iam_custom_role" "spending_stop_project" {
  role_id     = "mediSpendingStop"
  title       = "Spending stop: schedules and operations"
  description = "Pause Cloud Scheduler jobs and follow a Cloud Run update."
  permissions = ["cloudscheduler.jobs.list", "cloudscheduler.jobs.get", "cloudscheduler.jobs.pause", "run.operations.get"]
  depends_on  = [module.project_env]
}

resource "google_project_iam_member" "spending_stop" {
  for_each = {
    schedules = google_project_iam_custom_role.spending_stop_project.name
    start     = "roles/workflows.invoker"
    logs      = "roles/logging.logWriter"
  }
  project = var.project_id
  role    = each.value
  member  = "serviceAccount:${google_service_account.spending_stop.email}"
}

resource "google_workflows_workflow" "spending_stop" {
  name                = "spending-stop"
  region              = var.region
  description         = format("Takes medi-web offline and pauses the digest at $%s a month.", var.spending_stop_usd)
  service_account     = google_service_account.spending_stop.id
  call_log_level      = "LOG_ERRORS_ONLY"
  deletion_protection = false
  source_contents     = file("${path.module}/spending-stop.workflow.yaml")
  user_env_vars = {
    PROJECT_ID = var.project_id
    REGION     = var.region
    SERVICE    = google_cloud_run_v2_service.web.name
    LIMIT_USD  = tostring(var.spending_stop_usd)
  }
  depends_on = [module.project_env]
}

resource "google_eventarc_trigger" "spending_stop" {
  name            = "spending-stop"
  location        = var.region
  service_account = google_service_account.spending_stop.email

  matching_criteria {
    attribute = "type"
    value     = "google.cloud.pubsub.topic.v1.messagePublished"
  }
  transport {
    pubsub {
      topic = google_pubsub_topic.budget.id
    }
  }
  destination {
    workflow = google_workflows_workflow.spending_stop.id
  }

  depends_on = [google_project_iam_member.spending_stop, google_cloud_run_v2_service_iam_member.spending_stop]
}
