# Plan-only tests: a mock provider, no credentials, nothing is created.

mock_provider "google" {
  mock_data "google_project" {
    defaults = {
      number = "123456789012"
    }
  }
}

variables {
  project_id         = "medi-prod-4821"
  billing_account_id = "ABCDEF-012345-6789AB"
  alert_email        = "andy@example.com"
}

run "budget_is_ten_dollars_with_three_alerts" {
  command = plan

  assert {
    condition     = module.budget.amount_usd == 10
    error_message = "The monthly budget must be $10."
  }
  assert {
    condition     = module.budget.thresholds == tolist([0.5, 0.9, 1, 2])
    error_message = "The budget must alert at 50%, 90%, 100% and at the spending stop."
  }
  assert {
    condition     = module.budget.projects == toset(["projects/123456789012"])
    error_message = "The budget must cover the prod project only."
  }
}

run "turns_on_only_the_listed_apis" {
  command = plan

  assert {
    condition     = length(module.project_env.services) == 21
    error_message = "The runbook's expected plan counts 21 APIs; update it when this changes."
  }
}

run "refuses_a_bad_billing_account" {
  command = plan

  variables {
    billing_account_id = "XXXXXX-XXXXXX-XXXXXX"
  }

  expect_failures = [var.billing_account_id]
}
