# https://medi.andybernhagen.com for the web service only. The DNS record is in infra/dns.
# Google issues the certificate once that record exists.

resource "google_cloud_run_domain_mapping" "web" {
  count    = local.deployed && var.map_custom_domain ? 1 : 0
  name     = var.custom_domain
  location = var.region

  metadata {
    namespace = var.project_id
  }

  spec {
    route_name = google_cloud_run_v2_service.web[0].name
  }
}
