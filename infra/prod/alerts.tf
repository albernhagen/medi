# Emails to alert_email when something breaks (docs/runbooks/alerts.md). Google can charge for alerts
# from September 2027: about $0.35 each a month.

resource "google_monitoring_notification_channel" "email" {
  display_name = "Medi alerts"
  type         = "email"
  labels = {
    email_address = var.alert_email
  }
  depends_on = [module.project_env]
}

# The real address, so an expired certificate or a DNS mistake shows too. 3 regions every 5 minutes
# is about 26,000 checks a month; 1 million are free.
resource "google_monitoring_uptime_check_config" "site" {
  count            = var.map_custom_domain ? 1 : 0
  display_name     = "medi-web /sign-in"
  period           = "300s"
  timeout          = "30s" # the first page after a quiet spell waits for the service to start
  selected_regions = ["USA_OREGON", "USA_IOWA", "USA_VIRGINIA"]

  http_check {
    path           = "/sign-in"
    port           = 443
    use_ssl        = true
    validate_ssl   = true
    request_method = "GET"
    accepted_response_status_codes {
      status_class = "STATUS_CLASS_2XX"
    }
  }

  monitored_resource {
    type = "uptime_url"
    labels = {
      project_id = var.project_id
      host       = var.custom_domain
    }
  }

  depends_on = [module.project_env]
}

resource "google_monitoring_alert_policy" "site_down" {
  count                 = var.map_custom_domain ? 1 : 0
  display_name          = "Medi: the site is down"
  combiner              = "OR"
  severity              = "CRITICAL"
  notification_channels = [google_monitoring_notification_channel.email.id]

  conditions {
    display_name = "/sign-in fails from 2 or more regions for 5 minutes"
    condition_threshold {
      filter          = "resource.type = \"uptime_url\" AND metric.type = \"monitoring.googleapis.com/uptime_check/check_passed\" AND metric.labels.check_id = \"${google_monitoring_uptime_check_config.site[0].uptime_check_id}\""
      comparison      = "COMPARISON_GT"
      threshold_value = 1
      duration        = "300s"
      aggregations {
        alignment_period     = "600s"
        per_series_aligner   = "ALIGN_NEXT_OLDER"
        cross_series_reducer = "REDUCE_COUNT_FALSE"
        group_by_fields      = ["resource.label.project_id", "resource.label.host"]
      }
      trigger {
        count = 1
      }
    }
  }

  alert_strategy {
    auto_close = "86400s"
  }

  documentation {
    mime_type = "text/markdown"
    content   = "${local.public_url}/sign-in doesn't answer. What to do: docs/runbooks/alerts.md in the medi repo, \"The site is down\"."
  }
}

resource "google_monitoring_alert_policy" "errors" {
  for_each = {
    api = google_cloud_run_v2_service.api.name
    web = google_cloud_run_v2_service.web.name
  }
  display_name          = "Medi: server errors from ${each.value}"
  combiner              = "OR"
  severity              = "ERROR"
  notification_channels = [google_monitoring_notification_channel.email.id]

  conditions {
    display_name = "More than 5 server errors in 5 minutes"
    condition_threshold {
      filter          = "resource.type = \"cloud_run_revision\" AND resource.labels.service_name = \"${each.value}\" AND metric.type = \"run.googleapis.com/request_count\" AND metric.labels.response_code_class = \"5xx\""
      comparison      = "COMPARISON_GT"
      threshold_value = 5
      duration        = "0s"
      aggregations {
        alignment_period     = "300s"
        per_series_aligner   = "ALIGN_SUM"
        cross_series_reducer = "REDUCE_SUM"
      }
      trigger {
        count = 1
      }
    }
  }

  alert_strategy {
    auto_close = "86400s"
  }

  documentation {
    mime_type = "text/markdown"
    content   = "${each.value} answered with server errors. What to do: docs/runbooks/alerts.md in the medi repo, \"Server errors\"."
  }
}

locals {
  digest_runs = "resource.type = \"cloud_run_job\" AND resource.labels.job_name = \"${google_cloud_run_v2_job.digest.name}\" AND metric.type = \"run.googleapis.com/job/completed_execution_count\""
}

# A run fails only when someone's email didn't go out, so one failure is worth an alert. The 2-hour
# window keeps a morning of failures to one alert. Nine runs start each morning, and the longest
# quiet stretch between two mornings is 22 hours.
resource "google_monitoring_alert_policy" "digest" {
  count                 = var.digest_schedule_enabled ? 1 : 0
  display_name          = "Medi: the morning email"
  combiner              = "OR"
  severity              = "ERROR"
  notification_channels = [google_monitoring_notification_channel.email.id]

  conditions {
    display_name = "A run failed"
    condition_threshold {
      filter          = "${local.digest_runs} AND metric.labels.result = \"failed\""
      comparison      = "COMPARISON_GT"
      threshold_value = 0
      duration        = "0s"
      aggregations {
        alignment_period     = "7200s"
        per_series_aligner   = "ALIGN_SUM"
        cross_series_reducer = "REDUCE_SUM"
      }
      trigger {
        count = 1
      }
    }
  }

  conditions {
    display_name = "No run has succeeded for 23 hours"
    condition_absent {
      filter   = "${local.digest_runs} AND metric.labels.result = \"succeeded\""
      duration = "82800s"
      aggregations {
        alignment_period     = "300s"
        per_series_aligner   = "ALIGN_SUM"
        cross_series_reducer = "REDUCE_SUM"
      }
      trigger {
        count = 1
      }
    }
  }

  alert_strategy {
    auto_close = "86400s"
  }

  documentation {
    mime_type = "text/markdown"
    content   = "The daily email job failed or didn't run. What to do: docs/runbooks/alerts.md in the medi repo, \"The morning email\"."
  }
}

# Google sends the budget's status several times a day, also when nothing was spent, and each message
# rehearses the stop (ADR-0129). A gap only counts after a first success, so failures have their own
# condition. The case of `status` isn't documented, so the filters take any. Google
# documents `!=` with a regex, RE2 syntax with its (?i), and NOT for group filters only:
# https://docs.cloud.google.com/monitoring/api/v3/filters
locals {
  stop_runs      = "resource.type = \"workflows.googleapis.com/Workflow\" AND resource.labels.workflow_id = \"${google_workflows_workflow.spending_stop.name}\" AND metric.type = \"workflows.googleapis.com/finished_execution_count\""
  stop_succeeded = "monitoring.regex.full_match(\"(?i)succeeded\")"
}

resource "google_monitoring_alert_policy" "spending_stop" {
  display_name          = "Medi: the spending stop doesn't work"
  combiner              = "OR"
  severity              = "ERROR"
  notification_channels = [google_monitoring_notification_channel.email.id]

  conditions {
    display_name = "A run failed"
    condition_threshold {
      filter          = "${local.stop_runs} AND metric.labels.status != ${local.stop_succeeded}"
      comparison      = "COMPARISON_GT"
      threshold_value = 0
      duration        = "0s"
      aggregations {
        alignment_period     = "300s"
        per_series_aligner   = "ALIGN_SUM"
        cross_series_reducer = "REDUCE_SUM"
      }
      trigger {
        count = 1
      }
    }
  }

  conditions {
    display_name = "No successful run for 23 hours"
    condition_absent {
      filter   = "${local.stop_runs} AND metric.labels.status = ${local.stop_succeeded}"
      duration = "82800s"
      aggregations {
        alignment_period     = "300s"
        per_series_aligner   = "ALIGN_SUM"
        cross_series_reducer = "REDUCE_SUM"
      }
      trigger {
        count = 1
      }
    }
  }

  alert_strategy {
    auto_close = "86400s"
  }

  documentation {
    mime_type = "text/markdown"
    content   = "The site might not go offline at the spending limit. What to do: docs/runbooks/alerts.md in the medi repo, \"The spending stop\"."
  }
}
