# These lost their `[0]` when image_tag went away (ADR-0110). Terraform would follow the change
# anyway; written out so that nobody has to trust that. Delete once applied.

moved {
  from = google_cloud_run_v2_service.api[0]
  to   = google_cloud_run_v2_service.api
}

moved {
  from = google_cloud_run_v2_service.web[0]
  to   = google_cloud_run_v2_service.web
}

moved {
  from = google_cloud_run_v2_service_iam_member.web_invokes_api[0]
  to   = google_cloud_run_v2_service_iam_member.web_invokes_api
}

moved {
  from = google_cloud_run_v2_job.digest[0]
  to   = google_cloud_run_v2_job.digest
}

moved {
  from = google_cloud_run_v2_job_iam_member.scheduler_runs_digest[0]
  to   = google_cloud_run_v2_job_iam_member.scheduler_runs_digest
}
