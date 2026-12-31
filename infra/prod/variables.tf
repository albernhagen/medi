variable "project_id" {
  description = "The prod project's ID (runbook step 1)."
  type        = string

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{4,28}[a-z0-9]$", var.project_id))
    error_message = "project_id must be 6 to 30 lowercase letters, digits or hyphens, starting with a letter."
  }
}

variable "billing_account_id" {
  description = "Billing account linked to the project, as XXXXXX-XXXXXX-XXXXXX. Keep it in terraform.tfvars only."
  type        = string

  validation {
    condition     = can(regex("^[A-F0-9]{6}-[A-F0-9]{6}-[A-F0-9]{6}$", var.billing_account_id))
    error_message = "billing_account_id must look like XXXXXX-XXXXXX-XXXXXX (from gcloud billing accounts list)."
  }
}

variable "alert_email" {
  description = "Where alerts go. Keep it in terraform.tfvars only."
  type        = string

  validation {
    condition     = can(regex("^[^@\\s]+@[^@\\s]+\\.[^@\\s]+$", var.alert_email))
    error_message = "alert_email must be one email address."
  }
}

variable "owner_email" {
  description = "The Google account that manages the invite list on the site. Empty means alert_email's. Keep it in terraform.tfvars only."
  type        = string
  default     = ""

  validation {
    condition     = var.owner_email == "" || can(regex("^[^@\\s]+@[^@\\s]+\\.[^@\\s]+$", var.owner_email))
    error_message = "owner_email must be one email address, or empty."
  }
}

variable "spending_stop_usd" {
  description = "The site goes offline when a month's bill reaches this many dollars."
  type        = number
  default     = 20

  validation {
    condition     = var.spending_stop_usd > 10
    error_message = "spending_stop_usd must be above the $10 budget."
  }
}

variable "region" {
  description = "Default region for regional resources."
  type        = string
  default     = "us-central1"
}

variable "github_repository" {
  description = "The only repo whose main can deploy, as owner/name."
  type        = string
  default     = "albernhagen/medi"
}

variable "github_repository_id" {
  description = "That repo's numeric ID (gh api repos/<owner>/<name> --jq .id)."
  type        = string
  default     = "1082664729"
}

variable "custom_domain" {
  description = "The site's host name. Links, sign-in and the providers' User-Agent use it. infra/dns makes the record for it, so change both together."
  type        = string
  default     = "medi.andybernhagen.com"

  validation {
    condition     = can(regex("^medi(-[a-z0-9]+)?\\.andybernhagen\\.com$", var.custom_domain))
    error_message = "custom_domain must be Medi's own name under andybernhagen.com."
  }
}

variable "map_custom_domain" {
  description = "Map custom_domain to the web service (runbook step 9)."
  type        = bool
  default     = false
}

variable "google_client_id" {
  description = "OAuth client ID for Google sign-in (runbook step 10). Not a secret. Empty: sign-in is off."
  type        = string
  default     = ""

  validation {
    condition     = var.google_client_id == "" || endswith(var.google_client_id, ".apps.googleusercontent.com")
    error_message = "google_client_id must end in .apps.googleusercontent.com."
  }
}

variable "firebase_api_key" {
  description = "Firebase's web API key (runbook step 10). It names the project and is not a secret. Empty: sign-in is off."
  type        = string
  default     = ""
}

variable "digest_from" {
  description = "Sender of the daily email, such as Medi <digest@example.com>, on a domain verified in Resend (runbook step 12). The digest can't send without it."
  type        = string
  default     = ""
}

variable "digest_schedule_enabled" {
  description = "Start the digest job every morning and the alert check every 30 minutes. Turn on after a manual run worked (runbook step 12)."
  type        = bool
  default     = false

  validation {
    condition     = !var.digest_schedule_enabled || var.digest_from != ""
    error_message = "Set digest_from before digest_schedule_enabled: the digest can't send without a sender."
  }
}
