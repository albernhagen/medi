# Medi's own DNS record on Cloudflare (ADR-0085): one CNAME for the Cloud Run domain mapping in
# infra/prod. The andybernhagen.com zone is shared. The andy-intelligence repo manages its own
# records there, including the Search Console TXT on the apex: never declare or import those here.
#
# Only Andy plans and applies, on his machine. CI runs fmt, validate and the mocked tests and has
# no Cloudflare token. The token comes from CLOUDFLARE_API_TOKEN; it is never in the repo or tfvars.

terraform {
  required_version = ">= 1.16, < 2.0"
  required_providers {
    cloudflare = {
      source  = "cloudflare/cloudflare"
      version = "~> 5.28"
    }
  }

  # The same bucket as infra/prod, with its own prefix: `-backend-config="prefix=dns"` (runbook step 9).
  backend "gcs" {}
}

provider "cloudflare" {}

# Must stay DNS only (grey cloud): if Cloudflare proxies it, Google can't issue the certificate.
resource "cloudflare_dns_record" "medi" {
  zone_id = var.zone_id
  name    = var.custom_domain
  type    = "CNAME"
  content = "ghs.googlehosted.com"
  proxied = false
  ttl     = 300
  comment = "Managed by the medi repo, infra/dns (Cloud Run domain mapping)"
}
