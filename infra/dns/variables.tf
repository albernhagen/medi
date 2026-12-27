variable "zone_id" {
  description = "Cloudflare zone ID of andybernhagen.com (dashboard, the domain, Overview, API). Set in the gitignored terraform.tfvars."
  type        = string

  validation {
    condition     = can(regex("^[0-9a-f]{32}$", var.zone_id))
    error_message = "zone_id must be 32 hex digits."
  }
}

variable "custom_domain" {
  description = "Must match custom_domain in infra/prod."
  type        = string
  default     = "medi.andybernhagen.com"

  validation {
    condition     = can(regex("^medi(-[a-z0-9]+)?\\.andybernhagen\\.com$", var.custom_domain))
    error_message = "custom_domain must be Medi's own name under andybernhagen.com."
  }
}
