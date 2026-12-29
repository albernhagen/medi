terraform {
  required_version = ">= 1.16, < 2.0"
  required_providers {
    google = {
      source  = "hashicorp/google"
      version = "~> 8.8"
    }
  }
}

variable "billing_account_id" {
  description = "Billing account that owns the budget, as XXXXXX-XXXXXX-XXXXXX."
  type        = string
}

variable "project_number" {
  description = "Number (not ID) of the project the budget covers."
  type        = string
}

variable "display_name" {
  description = "Name shown in Billing, Budgets & alerts."
  type        = string
}

variable "amount_usd" {
  description = "Monthly budget in whole US dollars."
  type        = number

  validation {
    condition     = var.amount_usd > 0 && floor(var.amount_usd) == var.amount_usd
    error_message = "amount_usd must be a whole number of dollars above 0."
  }
}

variable "thresholds" {
  description = "Alert thresholds as fractions of the budget."
  type        = list(number)
  default     = [0.5, 0.9, 1.0]
}

variable "pubsub_topic" {
  description = "Topic that also gets the budget's status, several times a day. The emails stay on."
  type        = string
}

resource "google_billing_budget" "this" {
  billing_account = var.billing_account_id
  display_name    = var.display_name

  budget_filter {
    projects               = ["projects/${var.project_number}"]
    calendar_period        = "MONTH"
    credit_types_treatment = "INCLUDE_ALL_CREDITS"
  }

  amount {
    specified_amount {
      currency_code = "USD"
      units         = tostring(var.amount_usd)
    }
  }

  all_updates_rule {
    pubsub_topic                   = var.pubsub_topic
    schema_version                 = "1.0"
    disable_default_iam_recipients = false
  }

  dynamic "threshold_rules" {
    for_each = var.thresholds
    content {
      threshold_percent = threshold_rules.value
      spend_basis       = "CURRENT_SPEND"
    }
  }
}

output "name" {
  description = "Budget resource name."
  value       = google_billing_budget.this.name
}

output "amount_usd" {
  description = "The budget's monthly amount in US dollars, as sent to the Billing API."
  value       = tonumber(google_billing_budget.this.amount[0].specified_amount[0].units)
}

output "thresholds" {
  description = "Alert thresholds as fractions of the budget, as sent to the Billing API."
  value       = google_billing_budget.this.threshold_rules[*].threshold_percent
}

output "projects" {
  description = "Projects the budget covers."
  value       = toset(google_billing_budget.this.budget_filter[0].projects)
}
