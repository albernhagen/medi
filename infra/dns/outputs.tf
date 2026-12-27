output "record" {
  description = "The record this root manages."
  value       = "${cloudflare_dns_record.medi.name} CNAME ${cloudflare_dns_record.medi.content} (proxied = ${cloudflare_dns_record.medi.proxied})"
}
