# Plan-only: a mock provider, no token, nothing is created.

mock_provider "cloudflare" {}

variables {
  zone_id = "0123456789abcdef0123456789abcdef"
}

run "one_dns_only_record" {
  command = plan

  assert {
    condition     = cloudflare_dns_record.medi.name == "medi.andybernhagen.com" && cloudflare_dns_record.medi.type == "CNAME" && cloudflare_dns_record.medi.content == "ghs.googlehosted.com"
    error_message = "The record must point medi.andybernhagen.com at Google."
  }
  assert {
    condition     = cloudflare_dns_record.medi.proxied == false
    error_message = "The record must be DNS only, or Google can't issue the certificate."
  }
}

run "refuses_another_projects_name" {
  command = plan

  variables {
    custom_domain = "ai.andybernhagen.com"
  }

  expect_failures = [var.custom_domain]
}
