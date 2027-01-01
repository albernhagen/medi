# The one database: invites, saved areas, summaries, digest records and daily counts.

resource "google_firestore_database" "default" {
  name                    = "(default)" # only the default database gets the free tier
  location_id             = var.region
  type                    = "FIRESTORE_NATIVE"
  delete_protection_state = "DELETE_PROTECTION_ENABLED"
  deletion_policy         = "ABANDON"

  depends_on = [module.project_env]
}

# One backup a day, kept 7 days. How to restore: docs/runbooks/alerts.md, "Restore the database".
resource "google_firestore_backup_schedule" "daily" {
  database  = google_firestore_database.default.name
  retention = "604800s"
  daily_recurrence {}
}

# firestore.rules refuses every browser and mobile client. Medi's own services use IAM, which the
# rules don't apply to.
#
# Lines that are only a comment stay out of what is sent, so that editing one doesn't ask for an apply.
locals {
  firestore_rules = replace(file("${path.module}/../../firestore.rules"), "/(?m)^[ \\t]*//.*\\n/", "")
}

resource "google_firebaserules_ruleset" "firestore" {
  source {
    files {
      name    = "firestore.rules"
      content = local.firestore_rules
    }
  }

  depends_on = [google_firestore_database.default]
}

resource "google_firebaserules_release" "firestore" {
  name         = "cloud.firestore"
  ruleset_name = "projects/${var.project_id}/rulesets/${google_firebaserules_ruleset.firestore.name}"
}

# Firestore deletes a saved Open-Meteo answer once its expiresAt (24 hours after its fetch) has passed,
# usually within a day of it. The names are the ones apps/api/internal/providers/openmeteo/firestoreanswers
# writes; expiresAt must stay a Firestore Timestamp, because TTL ignores any other type. Without this, answers for places nobody opens again would stay forever.
resource "google_firestore_field" "open_meteo_answers_ttl" {
  database   = google_firestore_database.default.name
  collection = "openMeteoAnswers"
  field      = "expiresAt"

  ttl_config {}

  # No index: nothing queries by this field.
  index_config {}
}

# The same for Claude's codes and tokens, once their expiresAt has passed. The names are the ones
# apps/api/internal/mcpauth/firestoregrants writes, with expiresAt as a Timestamp. The API refuses an
# expired one whether or not it is deleted yet.
resource "google_firestore_field" "mcp_grants_ttl" {
  database   = google_firestore_database.default.name
  collection = "mcpGrants"
  field      = "expiresAt"

  ttl_config {}

  # No index: nothing queries by this field.
  index_config {}
}

# The same for saved snowpack summaries, whose expiresAt is when the reading is too old to use. The names
# are the ones apps/api/internal/snowpack/firestoresummary writes, with expiresAt as a Timestamp.
resource "google_firestore_field" "snowpack_summaries_ttl" {
  database   = google_firestore_database.default.name
  collection = "snowpackSummaries"
  field      = "expiresAt"

  ttl_config {}

  # No index: nothing queries by this field.
  index_config {}
}

# Forecast records (apps/api/internal/forecastcheck/firestorerecords) stay forever, so no ttl_config.
# Firestore would index each model's every day, about 500 entries a record that nothing queries by.
resource "google_firestore_field" "forecast_records_models" {
  database   = google_firestore_database.default.name
  collection = "forecastRecords"
  field      = "models"

  index_config {}
}
